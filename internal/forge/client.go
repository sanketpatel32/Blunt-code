package forge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"bluntcode/internal/redact"
)

const (
	gitHubAPIHost    = "api.github.com"
	bitbucketAPIHost = "api.bitbucket.org"

	maxResponseBody         = 8 << 20
	maxErrorBodyChars       = 512
	maxAutomaticRetryAfter  = 30 * time.Second
	defaultForgeHTTPTimeout = 30 * time.Second
)

var errRedirectRefused = errors.New("redirect refused")

// CredentialKind selects the REST authentication wire format. P1 only carries
// the credential; discovery and storage are P2 scope.
type CredentialKind int

const (
	CredentialAnonymous CredentialKind = iota
	CredentialBearer
	CredentialBasic
)

// Credential is an already-resolved REST credential. Username is required for
// CredentialBasic (the Bitbucket Atlassian email) and unused otherwise. Token
// is the bearer token or basic-auth password.
type Credential struct {
	Kind     CredentialKind
	Username string
	Token    string
}

// ClientConfig configures a forge client. HTTPClient exists for enterprise
// transport customization and tests; the client still constructs only exact
// production HTTPS API URLs and always overrides redirect handling to refuse
// redirects.
type ClientConfig struct {
	Credential Credential
	HTTPClient *http.Client
	UserAgent  string
	// ETags, when set, revalidates GitHub pull request list pages with
	// If-None-Match; a 304 reuses the cached page.
	ETags *ETagCache
}

// maxETagEntries bounds the in-memory cache. ponytail: a full cache is
// cleared wholesale; switch to LRU if many repos are polled at once.
const maxETagEntries = 256

// ETagCache keeps validated response pages in memory only, keyed by
// credential fingerprint and the exact request URL (repository and query).
type ETagCache struct {
	mu      sync.Mutex
	entries map[string]etagEntry
}

type etagEntry struct {
	etag   string
	body   []byte
	header http.Header
}

func NewETagCache() *ETagCache { return &ETagCache{entries: map[string]etagEntry{}} }

func (c *ETagCache) get(key string) (etagEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	return entry, ok
}

func (c *ETagCache) put(key string, entry etagEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[key]; !ok && len(c.entries) >= maxETagEntries {
		clear(c.entries)
	}
	c.entries[key] = entry
}

// Error is a redacted forge transport or protocol error. Message never
// contains an unredacted upstream body or credential material. RetryAfter is
// the server-supplied delay when one was present.
type Error struct {
	Host       Host
	Op         string
	StatusCode int
	RetryAfter time.Duration
	Message    string
	Err        error
}

func (e *Error) Error() string {
	prefix := string(e.Host)
	if prefix == "" {
		prefix = "forge"
	}
	if e.Op != "" {
		prefix += " " + e.Op
	}
	if e.StatusCode != 0 {
		prefix += fmt.Sprintf(": status %d", e.StatusCode)
	}
	detail := e.Message
	if e.Err != nil {
		if detail == "" || detail == e.Err.Error() {
			detail = e.Err.Error()
		} else {
			detail = e.Err.Error() + ": " + detail
		}
	}
	if detail == "" {
		return prefix
	}
	return prefix + ": " + detail
}

func (e *Error) Unwrap() error { return e.Err }

type apiClient struct {
	host       Host
	apiHost    string
	credential Credential
	http       *http.Client
	userAgent  string
	secrets    []string
	etags      *ETagCache
	// credentialKey fingerprints the credential for ETag cache keys, so a
	// cached page is reused only by the credential that fetched it.
	credentialKey string
}

func newAPIClient(host Host, cfg ClientConfig) (*apiClient, error) {
	var apiHost string
	switch host {
	case HostGitHub:
		apiHost = gitHubAPIHost
	case HostBitbucket:
		apiHost = bitbucketAPIHost
	default:
		return nil, fmt.Errorf("unsupported forge host %q", host)
	}
	if err := validateCredential(host, cfg.Credential); err != nil {
		return nil, err
	}

	hc := http.Client{Timeout: defaultForgeHTTPTimeout}
	if cfg.HTTPClient != nil {
		hc = *cfg.HTTPClient
	}
	if hc.Transport == nil {
		hc.Transport = http.DefaultTransport
	}
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return errRedirectRefused
	}

	userAgent := strings.TrimSpace(cfg.UserAgent)
	if userAgent == "" {
		userAgent = "BluntCode-Forge"
	}
	client := &apiClient{
		host:       host,
		apiHost:    apiHost,
		credential: cfg.Credential,
		http:       &hc,
		userAgent:  userAgent,
		etags:      cfg.ETags,
	}
	client.secrets = credentialSecrets(cfg.Credential)
	sum := sha256.Sum256([]byte(strconv.Itoa(int(cfg.Credential.Kind)) + "\x00" + cfg.Credential.Username + "\x00" + cfg.Credential.Token))
	client.credentialKey = hex.EncodeToString(sum[:])
	return client, nil
}

func validateCredential(host Host, credential Credential) error {
	switch credential.Kind {
	case CredentialAnonymous:
		if credential.Username != "" || credential.Token != "" {
			return fmt.Errorf("anonymous forge credential must not carry a username or token")
		}
	case CredentialBearer:
		if credential.Token == "" || strings.TrimSpace(credential.Token) != credential.Token {
			return fmt.Errorf("bearer forge credential requires an exact token")
		}
		if credential.Username != "" {
			return fmt.Errorf("bearer forge credential must not carry a username")
		}
	case CredentialBasic:
		if host != HostBitbucket {
			return fmt.Errorf("basic forge credentials are supported only for Bitbucket")
		}
		if credential.Username == "" || strings.TrimSpace(credential.Username) != credential.Username {
			return fmt.Errorf("basic forge credential requires an exact username")
		}
		if credential.Token == "" || strings.TrimSpace(credential.Token) != credential.Token {
			return fmt.Errorf("basic forge credential requires an exact token")
		}
	default:
		return fmt.Errorf("unsupported forge credential kind %d", credential.Kind)
	}
	return nil
}

func credentialSecrets(credential Credential) []string {
	var secrets []string
	if credential.Username != "" {
		secrets = append(secrets, credential.Username)
	}
	if credential.Token == "" {
		return secrets
	}
	secrets = append(secrets, credential.Token)
	switch credential.Kind {
	case CredentialBearer:
		secrets = append(secrets, "Bearer "+credential.Token)
	case CredentialBasic:
		pair := credential.Username + ":" + credential.Token
		encoded := base64.StdEncoding.EncodeToString([]byte(pair))
		secrets = append(secrets, pair, encoded, "Basic "+encoded)
	}
	return secrets
}

func (c *apiClient) apiURL(path string) string {
	return "https://" + c.apiHost + path
}

func (c *apiClient) validateAPIURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid API URL")
	}
	if u.Scheme != "https" || !strings.EqualFold(u.Host, c.apiHost) {
		return fmt.Errorf("refused URL outside allowlisted HTTPS API origin")
	}
	if u.User != nil || u.Fragment != "" {
		return fmt.Errorf("API URL must not contain userinfo or a fragment")
	}
	if !strings.HasPrefix(u.Path, "/") {
		return fmt.Errorf("API URL path is invalid")
	}
	return nil
}

// getJSON performs one bounded JSON GET. A Retry-After response is retried
// once when the wait is short enough for an interactive scan; longer waits are
// returned to the caller with the server-supplied duration rather than being
// retried early. All waiting is bound by the caller's context.
func (c *apiClient) getJSON(ctx context.Context, op, rawURL string, out any) (http.Header, error) {
	return c.doJSON(ctx, op, http.MethodGet, rawURL, nil, out, false)
}

// getJSONCached is getJSON revalidated through the client's ETag cache, if
// it has one.
func (c *apiClient) getJSONCached(ctx context.Context, op, rawURL string, out any) (http.Header, error) {
	return c.doJSON(ctx, op, http.MethodGet, rawURL, nil, out, c.etags != nil)
}

// sendJSON performs one write. Writes are never retried, not even after a
// short Retry-After: a repeated POST could create a second comment. The
// caller decides from WriteOutcomeUnknown whether the write may have landed.
func (c *apiClient) sendJSON(ctx context.Context, op, method, rawURL string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return c.newError(op, 0, 0, ErrProtocol, err.Error())
	}
	_, err = c.doJSON(ctx, op, method, rawURL, body, out, false)
	return err
}

func (c *apiClient) doJSON(ctx context.Context, op, method, rawURL string, payload []byte, out any, cached bool) (http.Header, error) {
	if err := c.validateAPIURL(rawURL); err != nil {
		return nil, c.newError(op, 0, 0, ErrProtocol, err.Error())
	}
	cacheKey := ""
	var hit etagEntry
	hasHit := false
	if cached {
		cacheKey = c.credentialKey + "\x00" + rawURL
		hit, hasHit = c.etags.get(cacheKey)
	}

	attempts := 2
	if method != http.MethodGet {
		attempts = 1
	}
	for attempt := 0; attempt < attempts; attempt++ {
		var reqBody io.Reader
		if payload != nil {
			reqBody = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, rawURL, reqBody)
		if err != nil {
			return nil, c.newError(op, 0, 0, ErrProtocol, err.Error())
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Accept", c.acceptHeader())
		req.Header.Set("User-Agent", c.userAgent)
		if c.host == HostGitHub {
			req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
		}
		c.setAuth(req)
		if hasHit {
			req.Header.Set("If-None-Match", hit.etag)
		}

		response, err := c.http.Do(req)
		if err != nil {
			return nil, c.transportError(op, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBody+1))
		closeErr := response.Body.Close()
		if readErr != nil {
			return nil, c.transportError(op, readErr)
		}
		if closeErr != nil {
			return nil, c.transportError(op, closeErr)
		}
		if len(body) > maxResponseBody {
			return nil, c.newError(op, response.StatusCode, 0, ErrProtocol, "response body exceeds the forge size cap")
		}

		header := response.Header.Clone()
		if response.StatusCode == http.StatusNotModified && hasHit {
			body, header = hit.body, hit.header.Clone()
		}
		if response.StatusCode >= 200 && response.StatusCode < 300 || response.StatusCode == http.StatusNotModified && hasHit {
			if len(body) == 0 {
				return nil, c.newError(op, response.StatusCode, 0, ErrProtocol, "empty JSON response body")
			}
			if err := json.Unmarshal(body, out); err != nil {
				return nil, c.newError(op, response.StatusCode, 0, ErrProtocol,
					fmt.Sprintf("invalid JSON response: %v: %s", err, c.bodySnippet(body)))
			}
			if etag := response.Header.Get("ETag"); cacheKey != "" && etag != "" && response.StatusCode != http.StatusNotModified {
				c.etags.put(cacheKey, etagEntry{etag: etag, body: body, header: header.Clone()})
			}
			return header, nil
		}

		retryAfter, hasRetryAfter := parseRetryAfter(response.Header.Get("Retry-After"))
		if hasRetryAfter && retryAfter <= maxAutomaticRetryAfter && retryableStatus(response.StatusCode) && attempt+1 < attempts {
			if err := waitForRetry(ctx, retryAfter); err != nil {
				return nil, c.newError(op, 0, retryAfter, contextSentinel(err), err.Error())
			}
			continue
		}
		return nil, c.statusError(op, response.StatusCode, retryAfter, hasRetryAfter, body)
	}
	return nil, c.newError(op, 0, 0, ErrProtocol, "retry loop exited unexpectedly")
}

func (c *apiClient) acceptHeader() string {
	if c.host == HostGitHub {
		return "application/vnd.github+json"
	}
	return "application/json"
}

func (c *apiClient) setAuth(req *http.Request) {
	switch c.credential.Kind {
	case CredentialBearer:
		req.Header.Set("Authorization", "Bearer "+c.credential.Token)
	case CredentialBasic:
		req.SetBasicAuth(c.credential.Username, c.credential.Token)
	}
}

func retryableStatus(status int) bool {
	return status == http.StatusForbidden || status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable
}

func parseRetryAfter(value string) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds < 0 {
			return 0, false
		}
		maxSeconds := int64(1<<63-1) / int64(time.Second)
		if seconds > maxSeconds {
			return time.Duration(1<<63 - 1), true
		}
		return time.Duration(seconds) * time.Second, true
	}
	if at, err := http.ParseTime(value); err == nil {
		if delay := time.Until(at); delay > 0 {
			return delay, true
		}
		return 0, true
	}
	return 0, false
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func contextSentinel(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func (c *apiClient) statusError(op string, status int, retryAfter time.Duration, hasRetryAfter bool, body []byte) error {
	if !hasRetryAfter {
		retryAfter = 0
	}
	var sentinel error
	switch status {
	case http.StatusUnauthorized:
		sentinel = ErrAuth
	case http.StatusNotFound:
		sentinel = ErrNotFound
	}
	detail := c.bodySnippet(body)
	if detail == "" {
		detail = http.StatusText(status)
	}
	return c.newError(op, status, retryAfter, sentinel, detail)
}

func (c *apiClient) transportError(op string, err error) error {
	if errors.Is(err, errRedirectRefused) {
		return c.newError(op, 0, 0, ErrProtocol, "redirect refused")
	}
	return c.newError(op, 0, 0, contextSentinel(err), err.Error())
}

func (c *apiClient) newError(op string, status int, retryAfter time.Duration, sentinel error, message string) *Error {
	return &Error{
		Host:       c.host,
		Op:         op,
		StatusCode: status,
		RetryAfter: retryAfter,
		Message:    c.redact(message),
		Err:        sentinel,
	}
}

func (c *apiClient) protocolError(op, message string) error {
	return c.newError(op, 0, 0, ErrProtocol, message)
}

func (c *apiClient) redact(text string) string {
	return redact.Credentials(text, c.secrets...)
}

func (c *apiClient) bodySnippet(body []byte) string {
	// Redact before truncation so a credential cut in half cannot leak as a
	// recognizable prefix in a returned error.
	text := c.redact(strings.ToValidUTF8(string(body), "�"))
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > maxErrorBodyChars {
		text = text[:maxErrorBodyChars] + "…"
	}
	return text
}
