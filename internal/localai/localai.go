// Package localai implements the G2 local remediation transport: a direct,
// loopback-only OpenAI-compatible chat request with no proxying or redirect
// following. It has no credential, cloud, or execution support.
package localai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxEndpointLen = 2048
	maxModelLen    = 200
	maxResponseLen = 128 << 10
)

var (
	// ErrEndpointNotLoopback marks a configured or actually dialed destination
	// outside loopback address space. The dial-time check is applied after DNS
	// resolution on every new connection.
	ErrEndpointNotLoopback = errors.New("local AI endpoint must use a loopback address")
	// ErrRedirectRefused marks an endpoint that attempted to move the request.
	ErrRedirectRefused = errors.New("local AI endpoint redirect refused")
)

// Config is the explicit local configuration required before a request can be
// made. Enabled is false by default in application settings.
type Config struct {
	Enabled  bool
	Endpoint string
	Model    string
}

// Input is the complete dynamic payload scope for G2. No free-form user
// prompt, finding message, path, repository metadata, or credential material
// may be added here.
type Input struct {
	RuleID  string
	Title   string
	Excerpt string
}

// Output is generated text only. It is returned for display/copying and is
// never applied, executed, or posted by this package.
type Output struct {
	Text  string
	Model string
}

// ValidateConfig checks operator-supplied settings before they are saved or
// used. A disabled configuration may hold a partial endpoint/model pair so the
// operator can prepare it before opting in; enabling requires both.
func ValidateConfig(cfg Config) error {
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Enabled && (cfg.Endpoint == "" || cfg.Model == "") {
		return errors.New("local AI requires both an endpoint and a model before it can be enabled")
	}
	if cfg.Endpoint != "" {
		if err := ValidateEndpoint(cfg.Endpoint); err != nil {
			return err
		}
	}
	if len(cfg.Model) > maxModelLen {
		return fmt.Errorf("local AI model must be at most %d characters", maxModelLen)
	}
	if !utf8.ValidString(cfg.Model) || strings.ContainsFunc(cfg.Model, unicode.IsControl) {
		return errors.New("local AI model must be printable UTF-8")
	}
	return nil
}

// ValidateEndpoint validates the parts knowable without DNS. Literal IPs are
// rejected immediately when non-loopback; hostnames are enforced again on the
// resolved address of every dial, which defeats DNS rebinding.
func ValidateEndpoint(endpoint string) error {
	if len(endpoint) > maxEndpointLen {
		return fmt.Errorf("local AI endpoint must be at most %d characters", maxEndpointLen)
	}
	if !utf8.ValidString(endpoint) || strings.ContainsFunc(endpoint, unicode.IsControl) {
		return errors.New("local AI endpoint must be printable UTF-8")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return errors.New("local AI endpoint must be an absolute http:// or https:// URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("local AI endpoint must use http:// or https://")
	}
	if u.User != nil {
		return errors.New("local AI endpoint must not embed credentials")
	}
	if u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("local AI endpoint must be a plain URL without credentials, query, or fragment")
	}
	if addr, err := netip.ParseAddr(u.Hostname()); err == nil && !isLoopback(addr) {
		return fmt.Errorf("%w: %s", ErrEndpointNotLoopback, addr)
	}
	return nil
}

func isLoopback(addr netip.Addr) bool {
	return addr.WithZone("").Unmap().IsLoopback()
}

// loopbackDialControl is the anti-DNS-rebinding boundary. net.Dialer invokes
// it with the concrete resolved address immediately before connecting, so a
// hostname that rebinds to a public or private address is refused even if an
// earlier lookup was loopback.
func loopbackDialControl(_ string, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("local AI dial address is invalid: %w", err)
	}
	if !isLoopback(ap.Addr()) {
		return fmt.Errorf("%w: %s", ErrEndpointNotLoopback, ap.Addr())
	}
	return nil
}

func newClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: loopbackDialControl}
	return &http.Client{
		Timeout: 90 * time.Second,
		Transport: &http.Transport{
			// nil means direct: unlike http.DefaultTransport this never honors
			// HTTP_PROXY/HTTPS_PROXY, which would otherwise become the actual
			// destination and defeat the loopback guarantee.
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectRefused
		},
	}
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model     string        `json:"model"`
	Messages  []chatMessage `json:"messages"`
	MaxTokens int           `json:"max_tokens"`
	Stream    bool          `json:"stream"`
}

// systemPrompt is fixed provider instructions. User-controlled data enters
// only through the three Input fields.
const systemPrompt = "You write defensive remediation guidance for one static-analysis finding. Return only concise remediation prose or a unified diff. The output is displayed read-only: it is never applied, executed, or posted. Do not include secrets or offensive exploitation instructions."

// Generate sends one explicit remediation request to the configured local
// OpenAI-compatible chat-completions endpoint.
func Generate(ctx context.Context, cfg Config, input Input) (Output, error) {
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.Model = strings.TrimSpace(cfg.Model)
	if err := ValidateConfig(cfg); err != nil {
		return Output{}, err
	}
	if !cfg.Enabled {
		return Output{}, errors.New("local AI is disabled")
	}
	user := "Rule: " + input.RuleID + "\nTitle: " + input.Title + "\n\nCode excerpt (up to 20 lines before and after the finding):\n" + input.Excerpt
	payload, err := json.Marshal(chatRequest{
		Model: cfg.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: user},
		},
		MaxTokens: 900,
		Stream:    false,
	})
	if err != nil {
		return Output{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return Output{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := newClient().Do(req)
	if err != nil {
		return Output{}, transportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return Output{}, ErrRedirectRefused
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// Do not echo the upstream body: local model servers often reflect the
		// prompt in errors, and the prompt contains source excerpts.
		return Output{}, fmt.Errorf("local AI endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseLen+1))
	if err != nil {
		return Output{}, err
	}
	if len(body) > maxResponseLen {
		return Output{}, errors.New("local AI response is too large")
	}
	var decoded struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return Output{}, errors.New("local AI endpoint returned invalid OpenAI-compatible JSON")
	}
	if len(decoded.Choices) == 0 || strings.TrimSpace(decoded.Choices[0].Message.Content) == "" {
		return Output{}, errors.New("local AI endpoint returned no remediation text")
	}
	model := decoded.Model
	if model == "" {
		model = cfg.Model
	}
	return Output{Text: strings.TrimSpace(decoded.Choices[0].Message.Content), Model: model}, nil
}

// transportError maps a client.Do failure to a payload-safe error. A hostile
// or compromised endpoint can reflect request material in malformed protocol
// elements, and Go's transport embeds those bytes in its error text — so only
// connection-class facts that cannot carry reflected content are preserved.
func transportError(err error) error {
	// Sentinel errors are static package text: they carry no reflected bytes
	// and callers switch on them, so they pass through unchanged.
	if errors.Is(err, ErrRedirectRefused) || errors.Is(err, ErrEndpointNotLoopback) {
		return err
	}
	switch {
	case errors.Is(err, context.Canceled):
		return errors.New("local AI request cancelled")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("local AI request timed out")
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("local AI endpoint refused the connection")
	case errors.Is(err, syscall.ECONNRESET):
		return errors.New("local AI endpoint reset the connection")
	case errors.Is(err, syscall.ECONNABORTED):
		return errors.New("local AI connection was aborted")
	case errors.Is(err, syscall.ETIMEDOUT):
		return errors.New("local AI connection timed out")
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return errors.New("local AI endpoint is unreachable")
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return errors.New("local AI endpoint name resolution failed")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return errors.New("local AI request timed out")
	}
	return errors.New("local AI request failed: transport or protocol error")
}
