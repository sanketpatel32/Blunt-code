// Package cloudai implements the G3 bring-your-own-key cloud remediation
// transport. Payload construction is separate from transmission so the API can
// show and re-verify the exact serialized request body before anything is sent.
package cloudai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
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
	ProviderOpenAICompatible = "openai-compatible"
	ProviderAnthropic        = "anthropic"

	maxEndpointLen = 2048
	maxModelLen    = 200
	maxKeyLen      = 512
	maxResponseLen = 128 << 10

	anthropicAPIVersion = "2026-10-21"
)

var (
	// ErrEndpointNotPublic marks a configured or actually dialed destination
	// outside public address space. The dial-time check is applied after DNS
	// resolution on every new connection, so rebinding cannot bypass it.
	ErrEndpointNotPublic = errors.New("cloud AI endpoint must use a public HTTPS address")
	// ErrRedirectRefused marks an endpoint that attempted to move the request.
	ErrRedirectRefused = errors.New("cloud AI endpoint redirect refused")
)

// Config is the explicitly stored cloud provider configuration. The credential
// is never part of Config: it lives only in the platform vault and is attached
// as a transport header at send time.
type Config struct {
	Enabled  bool
	Provider string
	Endpoint string
	Model    string
}

// Input is the complete dynamic payload scope. No free-form user prompt,
// finding message, path, repository metadata, or credential material may be
// added here.
type Input struct {
	RuleID  string
	Title   string
	Excerpt string
}

// Prepared is one exact provider request before credential headers are added.
// Body is the exact serialized JSON payload shown to the user and transmitted.
type Prepared struct {
	Provider string
	Endpoint string
	Model    string
	Body     []byte
}

// Output is generated text only. It is returned for display/copying and is
// never applied, executed, or posted by this package.
type Output struct {
	Text     string
	Model    string
	Provider string
}

// ValidProvider reports whether provider is one of the implemented provider
// wire formats.
func ValidProvider(provider string) bool {
	switch strings.TrimSpace(provider) {
	case ProviderOpenAICompatible, ProviderAnthropic:
		return true
	default:
		return false
	}
}

// ValidateConfig checks operator-supplied settings before they are saved or
// used. A disabled configuration may hold a partial destination/model pair so
// the operator can prepare it before opting in; enabling requires both.
func ValidateConfig(cfg Config) error {
	cfg.Provider = strings.TrimSpace(cfg.Provider)
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Provider != "" && !ValidProvider(cfg.Provider) {
		return errors.New("cloud AI provider must be openai-compatible or anthropic")
	}
	if cfg.Enabled && (cfg.Provider == "" || cfg.Endpoint == "" || cfg.Model == "") {
		return errors.New("cloud AI requires a provider, endpoint, and model before it can be enabled")
	}
	if cfg.Endpoint != "" {
		if err := ValidateEndpoint(cfg.Endpoint); err != nil {
			return err
		}
	}
	if len(cfg.Model) > maxModelLen {
		return fmt.Errorf("cloud AI model must be at most %d characters", maxModelLen)
	}
	if !utf8.ValidString(cfg.Model) || strings.ContainsFunc(cfg.Model, unicode.IsControl) {
		return errors.New("cloud AI model must be printable UTF-8")
	}
	return nil
}

// ValidateCredential checks a vault-bound API key without copying any part of
// it into an error. Keys are transport credentials, not prompts or identifiers.
func ValidateCredential(key []byte) error {
	if len(key) == 0 {
		return errors.New("cloud AI key is empty")
	}
	if len(key) > maxKeyLen {
		return errors.New("cloud AI key is too long")
	}
	text := string(key)
	if !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl) || strings.ContainsFunc(text, unicode.IsSpace) {
		return errors.New("cloud AI key must be printable UTF-8 without whitespace")
	}
	return nil
}

// ValidateEndpoint validates the parts knowable without DNS. Literal IPs are
// rejected immediately when non-public; hostnames are enforced again on the
// resolved address of every dial, which defeats DNS rebinding.
func ValidateEndpoint(endpoint string) error {
	if len(endpoint) > maxEndpointLen {
		return fmt.Errorf("cloud AI endpoint must be at most %d characters", maxEndpointLen)
	}
	if !utf8.ValidString(endpoint) || strings.ContainsFunc(endpoint, unicode.IsControl) {
		return errors.New("cloud AI endpoint must be printable UTF-8")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return errors.New("cloud AI endpoint must be an absolute https:// URL")
	}
	if u.Scheme != "https" {
		return errors.New("cloud AI endpoint must use https://")
	}
	if u.User != nil {
		return errors.New("cloud AI endpoint must not embed credentials")
	}
	if u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("cloud AI endpoint must be a plain URL without credentials, query, or fragment")
	}
	if addr, err := netip.ParseAddr(u.Hostname()); err == nil {
		if err := validatePublicAddress(addr); err != nil {
			return err
		}
	}
	return nil
}

var metadataPrefixes = []netip.Prefix{
	netip.MustParsePrefix("169.254.169.254/32"), // AWS, Azure, GCP, Oracle metadata
	netip.MustParsePrefix("169.254.169.253/32"), // AWS VPC DNS/metadata-adjacent resolver
	netip.MustParsePrefix("169.254.170.2/32"),   // AWS ECS task metadata
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
	netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IPv6 metadata
}

var blockedIPv4Prefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // unspecified/current network
	netip.MustParsePrefix("10.0.0.0/8"),      // private
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier-grade NAT
	netip.MustParsePrefix("127.0.0.0/8"),     // loopback
	netip.MustParsePrefix("169.254.0.0/16"),  // link-local, including common metadata
	netip.MustParsePrefix("172.16.0.0/12"),   // private
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("192.88.99.0/24"),  // deprecated 6to4 relay
	netip.MustParsePrefix("192.168.0.0/16"),  // private
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("224.0.0.0/4"),     // multicast
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved/broadcast
}

var blockedIPv6Prefixes = []netip.Prefix{
	netip.MustParsePrefix("::/96"),        // unspecified and deprecated IPv4-compatible forms
	netip.MustParsePrefix("64:ff9b::/96"), // NAT64 translated IPv4 form
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/23"), // protocol assignments, Teredo, benchmarking, documentation
	netip.MustParsePrefix("2002::/16"), // 6to4 transition addresses embed IPv4 destinations
	netip.MustParsePrefix("fc00::/7"),  // unique local/private
	netip.MustParsePrefix("fe80::/10"), // link-local
	netip.MustParsePrefix("fec0::/10"), // deprecated site-local
	netip.MustParsePrefix("ff00::/8"),  // multicast
}

func containsAny(prefixes []netip.Prefix, addr netip.Addr) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func validatePublicAddress(addr netip.Addr) error {
	addr = addr.WithZone("")
	if !addr.IsValid() {
		return fmt.Errorf("%w: invalid resolved address", ErrEndpointNotPublic)
	}
	if addr.Is4In6() {
		return fmt.Errorf("%w: IPv4-mapped IPv6 form %s", ErrEndpointNotPublic, addr)
	}
	if containsAny(metadataPrefixes, addr) {
		return fmt.Errorf("%w: metadata address %s", ErrEndpointNotPublic, addr)
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() || !addr.IsGlobalUnicast() {
		return fmt.Errorf("%w: non-public address %s", ErrEndpointNotPublic, addr)
	}
	if addr.Is4() && containsAny(blockedIPv4Prefixes, addr) {
		return fmt.Errorf("%w: non-public address %s", ErrEndpointNotPublic, addr)
	}
	if addr.Is6() && containsAny(blockedIPv6Prefixes, addr) {
		return fmt.Errorf("%w: non-public address %s", ErrEndpointNotPublic, addr)
	}
	return nil
}

// publicDialControl is the anti-DNS-rebinding boundary. net.Dialer invokes it
// with the concrete resolved address immediately before connecting.
func publicDialControl(_ string, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("cloud AI dial address is invalid: %w", err)
	}
	return validatePublicAddress(ap.Addr())
}

func newClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: publicDialControl}
	return &http.Client{
		Timeout: 90 * time.Second,
		Transport: &http.Transport{
			// nil means direct: unlike http.DefaultTransport this never honors
			// HTTP_PROXY/HTTPS_PROXY, which would otherwise become the actual
			// destination and defeat the public-address guarantee.
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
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

type openAIRequest struct {
	Model     string        `json:"model"`
	Messages  []chatMessage `json:"messages"`
	MaxTokens int           `json:"max_tokens"`
	Stream    bool          `json:"stream"`
}

type anthropicRequest struct {
	Model     string        `json:"model"`
	MaxTokens int           `json:"max_tokens"`
	System    string        `json:"system"`
	Messages  []chatMessage `json:"messages"`
	Stream    bool          `json:"stream"`
}

// systemPrompt is fixed provider instructions. User-controlled data enters
// only through the three Input fields.
const systemPrompt = "You write defensive remediation guidance for one static-analysis finding. Return only concise remediation prose or a unified diff. The output is displayed read-only: it is never applied, executed, or posted. Do not include secrets or offensive exploitation instructions."

func normalizedConfig(cfg Config) Config {
	cfg.Provider = strings.TrimSpace(cfg.Provider)
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.Model = strings.TrimSpace(cfg.Model)
	return cfg
}

// Prepare builds the exact serialized provider request body without sending
// it. Deterministic struct encoding keeps preview, digest, confirmation and
// transmission byte-for-byte identical.
func Prepare(cfg Config, input Input) (Prepared, error) {
	cfg = normalizedConfig(cfg)
	if err := ValidateConfig(cfg); err != nil {
		return Prepared{}, err
	}
	if !cfg.Enabled {
		return Prepared{}, errors.New("cloud AI is disabled")
	}
	user := "Rule: " + input.RuleID + "\nTitle: " + input.Title + "\n\nCode excerpt (up to 20 lines before and after the finding):\n" + input.Excerpt
	prepared := Prepared{Provider: cfg.Provider, Endpoint: cfg.Endpoint, Model: cfg.Model}
	var payload []byte
	var err error
	switch cfg.Provider {
	case ProviderOpenAICompatible:
		payload, err = json.Marshal(openAIRequest{
			Model: cfg.Model,
			Messages: []chatMessage{
				{Role: "system", Content: systemPrompt},
				{Role: "user", Content: user},
			},
			MaxTokens: 900,
			Stream:    false,
		})
	case ProviderAnthropic:
		payload, err = json.Marshal(anthropicRequest{
			Model:     cfg.Model,
			MaxTokens: 900,
			System:    systemPrompt,
			Messages:  []chatMessage{{Role: "user", Content: user}},
			Stream:    false,
		})
	default:
		return Prepared{}, errors.New("cloud AI provider must be openai-compatible or anthropic")
	}
	if err != nil {
		return Prepared{}, err
	}
	prepared.Body = payload
	return prepared, nil
}

// PayloadSHA256 is the digest of only the serialized provider request body.
// It is exposed for user inspection; transmission requires ConfirmationSHA256,
// which also binds destination and finding identity.
func PayloadSHA256(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// ConfirmationSHA256 binds the exact serialized body to the selected finding,
// scan profile, provider, endpoint, and model. It deliberately excludes the
// credential. Length-prefixing makes concatenation unambiguous.
func ConfirmationSHA256(scanID, findingID, scanProfile string, prepared Prepared) string {
	h := sha256.New()
	write := func(part string) {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(part)))
		_, _ = h.Write(length[:])
		_, _ = h.Write([]byte(part))
	}
	write("bluntcode-cloud-ai-confirmation-v1")
	write(scanID)
	write(findingID)
	write(scanProfile)
	write(prepared.Provider)
	write(prepared.Endpoint)
	write(prepared.Model)
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(prepared.Body)))
	_, _ = h.Write(length[:])
	_, _ = h.Write(prepared.Body)
	return hex.EncodeToString(h.Sum(nil))
}

// Doer is the minimal dependency-injected HTTP transport used by tests.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Client transmits one prepared request. A nil Doer installs the direct,
// no-proxy, public-IP-only HTTPS transport.
type Client struct {
	doer Doer
}

func NewClient(doer Doer) *Client {
	if doer == nil {
		doer = newClient()
	}
	return &Client{doer: doer}
}

// Send transmits exactly prepared.Body. The credential is attached only as a
// provider authorization header; it is never placed in the URL, payload, or
// response parsing path.
func (c *Client) Send(ctx context.Context, prepared Prepared, key []byte) (Output, error) {
	if err := ValidateConfig(Config{Enabled: true, Provider: prepared.Provider, Endpoint: prepared.Endpoint, Model: prepared.Model}); err != nil {
		return Output{}, err
	}
	if err := ValidateCredential(key); err != nil {
		return Output{}, err
	}
	if len(prepared.Body) == 0 || !json.Valid(prepared.Body) {
		return Output{}, errors.New("cloud AI prepared payload is invalid")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, prepared.Endpoint, bytes.NewReader(prepared.Body))
	if err != nil {
		return Output{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	switch prepared.Provider {
	case ProviderOpenAICompatible:
		req.Header.Set("Authorization", "Bearer "+string(key))
	case ProviderAnthropic:
		req.Header.Set("x-api-key", string(key))
		req.Header.Set("anthropic-version", anthropicAPIVersion)
	}
	resp, err := c.doer.Do(req)
	if err != nil {
		return Output{}, transportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return Output{}, ErrRedirectRefused
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// Do not echo the upstream body: providers can reflect request material
		// in errors, and the prompt contains source excerpts.
		return Output{}, fmt.Errorf("cloud AI endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseLen+1))
	if err != nil {
		return Output{}, errors.New("cloud AI response could not be read safely")
	}
	if len(body) > maxResponseLen {
		return Output{}, errors.New("cloud AI response is too large")
	}
	switch prepared.Provider {
	case ProviderOpenAICompatible:
		return parseOpenAIResponse(body, prepared)
	default:
		return parseAnthropicResponse(body, prepared)
	}
}

// transportError maps a client.Do failure to a payload-safe error. A hostile
// or compromised endpoint can reflect request material in malformed protocol
// elements, and Go's transport embeds those bytes in its error text - so only
// connection-class facts that cannot carry reflected content are preserved.
func transportError(err error) error {
	// Sentinel errors are static package text: they carry no reflected bytes
	// and callers switch on them, so they pass through unchanged.
	if errors.Is(err, ErrRedirectRefused) || errors.Is(err, ErrEndpointNotPublic) {
		return err
	}
	switch {
	case errors.Is(err, context.Canceled):
		return errors.New("cloud AI request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("cloud AI request timed out")
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("cloud AI endpoint refused the connection")
	case errors.Is(err, syscall.ECONNRESET):
		return errors.New("cloud AI endpoint reset the connection")
	case errors.Is(err, syscall.ECONNABORTED):
		return errors.New("cloud AI connection was aborted")
	case errors.Is(err, syscall.ETIMEDOUT):
		return errors.New("cloud AI connection timed out")
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return errors.New("cloud AI endpoint is unreachable")
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return errors.New("cloud AI endpoint name resolution failed")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return errors.New("cloud AI request timed out")
	}
	return errors.New("cloud AI request failed: transport or protocol error")
}

func parseOpenAIResponse(body []byte, prepared Prepared) (Output, error) {
	var decoded struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return Output{}, errors.New("cloud AI endpoint returned invalid OpenAI-compatible JSON")
	}
	if len(decoded.Choices) == 0 || strings.TrimSpace(decoded.Choices[0].Message.Content) == "" {
		return Output{}, errors.New("cloud AI endpoint returned no remediation text")
	}
	model := decoded.Model
	if model == "" {
		model = prepared.Model
	}
	return Output{Text: strings.TrimSpace(decoded.Choices[0].Message.Content), Model: model, Provider: prepared.Provider}, nil
}

func parseAnthropicResponse(body []byte, prepared Prepared) (Output, error) {
	var decoded struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return Output{}, errors.New("cloud AI endpoint returned invalid Anthropic Messages JSON")
	}
	parts := make([]string, 0, len(decoded.Content))
	for _, block := range decoded.Content {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			parts = append(parts, strings.TrimSpace(block.Text))
		}
	}
	if len(parts) == 0 {
		return Output{}, errors.New("cloud AI endpoint returned no remediation text")
	}
	model := decoded.Model
	if model == "" {
		model = prepared.Model
	}
	return Output{Text: strings.Join(parts, "\n"), Model: model, Provider: prepared.Provider}, nil
}
