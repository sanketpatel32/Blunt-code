package cloudai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const testKey = "sk-test-0123456789abcdef"

func validConfig(provider string) Config {
	endpoint := "https://api.example.test/v1/chat/completions"
	if provider == ProviderAnthropic {
		endpoint = "https://api.example.test/v1/messages"
	}
	return Config{Enabled: true, Provider: provider, Endpoint: endpoint, Model: "test-model"}
}

func TestValidateEndpointRequiresHTTPSPublicDestination(t *testing.T) {
	valid := []string{
		"https://api.openai.com/v1/chat/completions",
		"https://api.anthropic.com/v1/messages",
		"https://1.1.1.1/v1/chat/completions",
		"https://[2606:4700:4700::1111]/v1/messages",
	}
	for _, endpoint := range valid {
		if err := ValidateEndpoint(endpoint); err != nil {
			t.Errorf("ValidateEndpoint(%q) = %v, want nil", endpoint, err)
		}
	}
	invalid := []string{
		"http://api.openai.com/v1/chat/completions",
		"https://127.0.0.1/v1/chat/completions",
		"https://[::1]/v1/chat/completions",
		"https://10.0.0.8/v1/chat/completions",
		"https://172.16.0.8/v1/chat/completions",
		"https://192.168.1.10/v1/chat/completions",
		"https://169.254.169.254/latest/meta-data",
		"https://100.100.100.200/latest/meta-data",
		"https://[fd00:ec2::254]/latest/meta-data",
		"https://[::ffff:8.8.8.8]/v1/chat/completions",
		"https://[::ffff:127.0.0.1]/v1/chat/completions",
		"https://0.0.0.0/v1/chat/completions",
		"https://224.0.0.1/v1/chat/completions",
		"https://100.64.0.1/v1/chat/completions",
		"https://192.0.2.1/v1/chat/completions",
		"https://[fc00::1]/v1/chat/completions",
		"https://[fe80::1]/v1/chat/completions",
		"https://[ff02::1]/v1/chat/completions",
		"https://[64:ff9b::7f00:1]/v1/chat/completions",
		"https://[2002:a9fe:a9fe::]/v1/chat/completions",
		"https://[fec0::1]/v1/chat/completions",
		"https://user:pass@api.openai.com/v1/chat/completions",
		"https://api.openai.com/v1/chat/completions?x=1",
		"api.openai.com/v1/chat/completions",
	}
	for _, endpoint := range invalid {
		if err := ValidateEndpoint(endpoint); err == nil {
			t.Errorf("ValidateEndpoint(%q) = nil, want refusal", endpoint)
		}
	}
}

func TestPublicDialControlChecksActualResolvedIP(t *testing.T) {
	for _, address := range []string{"1.1.1.1:443", "[2606:4700:4700::1111]:443"} {
		if err := publicDialControl("tcp", address, nil); err != nil {
			t.Errorf("publicDialControl(%s) = %v, want nil", address, err)
		}
	}
	for _, address := range []string{
		"127.0.0.1:443", "10.0.0.8:443", "192.168.1.10:443", "169.254.169.254:443",
		"100.64.0.1:443", "224.0.0.1:443", "[::1]:443", "[fc00::1]:443", "[fe80::1]:443",
		"[::ffff:8.8.8.8]:443", "[::ffff:127.0.0.1]:443", "[fd00:ec2::254]:443",
		"[2002:a9fe:a9fe::]:443", "[fec0::1]:443",
	} {
		if err := publicDialControl("tcp", address, nil); !errors.Is(err, ErrEndpointNotPublic) {
			t.Errorf("publicDialControl(%s) = %v, want ErrEndpointNotPublic", address, err)
		}
	}
}

func TestSecureTransportDialContextRefusesResolvedLoopback(t *testing.T) {
	client := newClient()
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T, want *http.Transport", client.Transport)
	}
	// localhost exercises the post-resolution dial boundary without depending on
	// external network access: every resolved loopback address must be refused
	// before a connection attempt can carry payload bytes.
	_, err := transport.DialContext(context.Background(), "tcp", "localhost:443")
	if !errors.Is(err, ErrEndpointNotPublic) {
		t.Fatalf("DialContext(localhost) = %v, want ErrEndpointNotPublic", err)
	}
}

func TestSecureClientDisablesProxyAndRedirects(t *testing.T) {
	client := newClient()
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T, want *http.Transport", client.Transport)
	}
	if transport.Proxy != nil {
		t.Fatal("cloud transport must not use a proxy function")
	}
	if transport.DialContext == nil {
		t.Fatal("cloud transport missing validating DialContext")
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.example.test/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CheckRedirect(req, nil); !errors.Is(err, ErrRedirectRefused) {
		t.Fatalf("CheckRedirect = %v, want ErrRedirectRefused", err)
	}
}

func TestPrepareOpenAIPayloadIsExactAndCredentialFree(t *testing.T) {
	prepared, err := Prepare(validConfig(ProviderOpenAICompatible), Input{RuleID: "rule-x", Title: "title-x", Excerpt: "line 1\nline 2"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := Prepare(validConfig(ProviderOpenAICompatible), Input{RuleID: "rule-x", Title: "title-x", Excerpt: "line 1\nline 2"})
	if err != nil {
		t.Fatal(err)
	}
	if string(prepared.Body) != string(again.Body) {
		t.Fatalf("payload serialization is not deterministic:\n%s\n%s", prepared.Body, again.Body)
	}
	var payload struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		MaxTokens int  `json:"max_tokens"`
		Stream    bool `json:"stream"`
	}
	if err := json.Unmarshal(prepared.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Model != "test-model" || len(payload.Messages) != 2 || payload.Messages[0].Role != "system" || payload.Messages[1].Role != "user" || payload.MaxTokens != 900 || payload.Stream {
		t.Fatalf("OpenAI payload shape mismatch: %s", prepared.Body)
	}
	user := payload.Messages[1].Content
	for _, want := range []string{"Rule: rule-x", "Title: title-x", "line 1\nline 2"} {
		if !strings.Contains(user, want) {
			t.Errorf("payload missing %q: %q", want, user)
		}
	}
	if strings.Contains(string(prepared.Body), testKey) || strings.Contains(prepared.Endpoint, testKey) {
		t.Fatalf("credential material in prepared request: %s %s", prepared.Endpoint, prepared.Body)
	}
	sum := sha256.Sum256(prepared.Body)
	if got, want := PayloadSHA256(prepared.Body), hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("PayloadSHA256 = %s, want %s", got, want)
	}
}

func TestPrepareAnthropicPayloadMatchesMessagesSchema(t *testing.T) {
	prepared, err := Prepare(validConfig(ProviderAnthropic), Input{RuleID: "rule-x", Title: "title-x", Excerpt: "line 1"})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		System    string `json:"system"`
		Messages  []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Stream bool `json:"stream"`
	}
	if err := json.Unmarshal(prepared.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Model != "test-model" || payload.MaxTokens != 900 || payload.System == "" || len(payload.Messages) != 1 || payload.Messages[0].Role != "user" || payload.Stream {
		t.Fatalf("Anthropic payload shape mismatch: %s", prepared.Body)
	}
	if strings.Contains(string(prepared.Body), "Authorization") || strings.Contains(string(prepared.Body), testKey) {
		t.Fatalf("credential or authorization material in payload: %s", prepared.Body)
	}
}

func TestConfirmationDigestBindsFindingDestinationProfileAndPayload(t *testing.T) {
	prepared, err := Prepare(validConfig(ProviderOpenAICompatible), Input{RuleID: "r", Title: "t", Excerpt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	base := ConfirmationSHA256("scan", "finding", "standard", prepared)
	if base == PayloadSHA256(prepared.Body) {
		t.Fatal("confirmation digest must bind more than the body bytes")
	}
	mutations := map[string]func() string{
		"scan":    func() string { return ConfirmationSHA256("scan2", "finding", "standard", prepared) },
		"finding": func() string { return ConfirmationSHA256("scan", "finding2", "standard", prepared) },
		"profile": func() string { return ConfirmationSHA256("scan", "finding", "deep", prepared) },
		"provider": func() string {
			changed := prepared
			changed.Provider = ProviderAnthropic
			return ConfirmationSHA256("scan", "finding", "standard", changed)
		},
		"endpoint": func() string {
			changed := prepared
			changed.Endpoint = "https://other.example.test/v1/chat/completions"
			return ConfirmationSHA256("scan", "finding", "standard", changed)
		},
		"model": func() string {
			changed := prepared
			changed.Model = "other-model"
			return ConfirmationSHA256("scan", "finding", "standard", changed)
		},
		"payload": func() string {
			changed := prepared
			changed.Body = append([]byte(nil), prepared.Body...)
			changed.Body[len(changed.Body)-2] = 'x'
			return ConfirmationSHA256("scan", "finding", "standard", changed)
		},
	}
	for name, digest := range mutations {
		if got := digest(); got == base {
			t.Errorf("confirmation digest did not change with %s", name)
		}
	}
}

type errorBody struct{ err error }

func (b errorBody) Read([]byte) (int, error) { return 0, b.err }
func (b errorBody) Close() error             { return nil }

type errorDoer struct{ err error }

func (d errorDoer) Do(*http.Request) (*http.Response, error) { return nil, d.err }

type responseErrorDoer struct{ err error }

func (d responseErrorDoer) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: errorBody{err: d.err}}, nil
}

type fakeDoer struct {
	calls    int
	request  *http.Request
	body     []byte
	response string
	status   int
}

func (f *fakeDoer) Do(req *http.Request) (*http.Response, error) {
	f.calls++
	f.request = req.Clone(context.Background())
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	f.body = body
	status := f.status
	if status == 0 {
		status = 200
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(f.response)), Request: req}, nil
}

func TestSendTransmitsExactBodyAndCredentialOnlyInHeader(t *testing.T) {
	prepared, err := Prepare(validConfig(ProviderOpenAICompatible), Input{RuleID: "r", Title: "t", Excerpt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeDoer{response: `{"model":"test-model","choices":[{"message":{"content":"inert cloud remediation"}}]}`}
	out, err := NewClient(fake).Send(context.Background(), prepared, []byte(testKey))
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "inert cloud remediation" || out.Provider != ProviderOpenAICompatible {
		t.Fatalf("output = %#v", out)
	}
	if fake.calls != 1 || string(fake.body) != string(prepared.Body) {
		t.Fatalf("sent body mismatch, calls=%d body=%s want=%s", fake.calls, fake.body, prepared.Body)
	}
	if got := fake.request.Header.Get("Authorization"); got != "Bearer "+testKey {
		t.Fatalf("Authorization header mismatch")
	}
	if strings.Contains(fake.request.URL.String(), testKey) || strings.Contains(string(fake.body), testKey) {
		t.Fatal("credential appeared in URL or payload")
	}
}

func TestSendAnthropicUsesMessagesHeadersAndParsesTextBlocks(t *testing.T) {
	prepared, err := Prepare(validConfig(ProviderAnthropic), Input{RuleID: "r", Title: "t", Excerpt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeDoer{response: `{"model":"claude-test","content":[{"type":"text","text":"first"},{"type":"text","text":"second"}]}`}
	out, err := NewClient(fake).Send(context.Background(), prepared, []byte(testKey))
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "first\nsecond" || out.Model != "claude-test" {
		t.Fatalf("output = %#v", out)
	}
	if got := fake.request.Header.Get("x-api-key"); got != testKey {
		t.Fatalf("x-api-key header mismatch")
	}
	if got := fake.request.Header.Get("anthropic-version"); got != anthropicAPIVersion {
		t.Fatalf("anthropic-version = %q", got)
	}
	if got := fake.request.Header.Get("Authorization"); got != "" {
		t.Fatalf("Anthropic request unexpectedly used Authorization header")
	}
}

func TestSendTransportErrorDropsReflectedPayloadAndCredential(t *testing.T) {
	prepared, err := Prepare(validConfig(ProviderOpenAICompatible), Input{RuleID: "r", Title: "t", Excerpt: "source-line-review-xyzzy"})
	if err != nil {
		t.Fatal(err)
	}
	reflected := errors.New("transport reflected source-line-review-xyzzy and " + testKey)
	_, err = NewClient(errorDoer{err: reflected}).Send(context.Background(), prepared, []byte(testKey))
	if err == nil {
		t.Fatal("Send succeeded with a transport failure")
	}
	if strings.Contains(err.Error(), "source-line-review-xyzzy") || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "transport reflected") {
		t.Fatalf("transport error leaked reflected payload or credential material: %v", err)
	}
}

func TestSendResponseReadErrorDropsReflectedPayload(t *testing.T) {
	prepared, err := Prepare(validConfig(ProviderOpenAICompatible), Input{RuleID: "r", Title: "t", Excerpt: "source-line-review-xyzzy"})
	if err != nil {
		t.Fatal(err)
	}
	// Framing/trailer errors from a hostile peer must not carry reflected
	// payload text into user-facing errors.
	reader := responseErrorDoer{err: errors.New("trailer reflected source-line-review-xyzzy")}
	_, err = NewClient(reader).Send(context.Background(), prepared, []byte(testKey))
	if err == nil {
		t.Fatal("Send succeeded with a response-read failure")
	}
	if strings.Contains(err.Error(), "source-line-review-xyzzy") || strings.Contains(err.Error(), "trailer reflected") {
		t.Fatalf("response-read error leaked reflected payload content: %v", err)
	}
}

func TestSendRefusesRedirectAndDoesNotEchoUpstreamErrorBody(t *testing.T) {
	prepared, err := Prepare(validConfig(ProviderOpenAICompatible), Input{RuleID: "r", Title: "t", Excerpt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	redirect := &fakeDoer{status: http.StatusFound, response: `{"error":"` + testKey + ` reflected prompt"}`}
	if _, err := NewClient(redirect).Send(context.Background(), prepared, []byte(testKey)); !errors.Is(err, ErrRedirectRefused) {
		t.Fatalf("redirect error = %v, want ErrRedirectRefused", err)
	}
	failure := &fakeDoer{status: http.StatusBadRequest, response: `{"error":"` + testKey + ` reflected prompt"}`}
	_, err = NewClient(failure).Send(context.Background(), prepared, []byte(testKey))
	if err == nil || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "reflected prompt") {
		t.Fatalf("upstream error leaked response material: %v", err)
	}
	if !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("upstream error = %v, want status-only failure", err)
	}
}

func TestValidateCredentialRejectsBadKeysWithoutEchoingThem(t *testing.T) {
	for _, key := range [][]byte{nil, {}, []byte("with space"), []byte("with\nnewline"), make([]byte, maxKeyLen+1)} {
		err := ValidateCredential(key)
		if err == nil {
			t.Errorf("ValidateCredential(%q) = nil, want refusal", string(key))
		} else if strings.Contains(err.Error(), string(key)) && len(key) > 0 {
			t.Errorf("credential validation error echoes key: %q", err)
		}
	}
}
