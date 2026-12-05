package forge

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

type recordedRequest struct {
	Method        string
	Scheme        string
	Host          string
	Path          string
	RawQuery      string
	Authorization string
	Accept        string
}

type rewriteTransport struct {
	targetScheme string
	targetHost   string
	base         http.RoundTripper

	mu       sync.Mutex
	requests []recordedRequest
}

func (t *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.mu.Lock()
	t.requests = append(t.requests, recordedRequest{
		Method:        req.Method,
		Scheme:        req.URL.Scheme,
		Host:          req.URL.Host,
		Path:          req.URL.Path,
		RawQuery:      req.URL.RawQuery,
		Authorization: req.Header.Get("Authorization"),
		Accept:        req.Header.Get("Accept"),
	})
	t.mu.Unlock()

	clone := req.Clone(req.Context())
	clone.URL.Scheme = t.targetScheme
	clone.URL.Host = t.targetHost
	clone.Host = ""
	return t.base.RoundTrip(clone)
}

func (t *rewriteTransport) snapshot() []recordedRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]recordedRequest(nil), t.requests...)
}

func newTestForge(t *testing.T, host Host, handler http.Handler, credential Credential) (Forge, *rewriteTransport) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse httptest URL: %v", err)
	}
	transport := &rewriteTransport{
		targetScheme: serverURL.Scheme,
		targetHost:   serverURL.Host,
		base:         http.DefaultTransport,
	}
	cfg := ClientConfig{
		Credential: credential,
		HTTPClient: &http.Client{Transport: transport, Timeout: 5 * time.Second},
	}
	var client Forge
	switch host {
	case HostGitHub:
		client, err = NewGitHub(cfg)
	case HostBitbucket:
		client, err = NewBitbucket(cfg)
	default:
		t.Fatalf("unsupported test host %q", host)
	}
	if err != nil {
		t.Fatalf("construct forge client: %v", err)
	}
	return client, transport
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func requireProductionRequest(t *testing.T, got recordedRequest, apiHost string) {
	t.Helper()
	if got.Scheme != "https" || got.Host != apiHost {
		t.Fatalf("request before test rewrite = %s://%s, want https://%s", got.Scheme, got.Host, apiHost)
	}
}

func sha40(char byte) string {
	buf := make([]byte, 40)
	for i := range buf {
		buf[i] = char
	}
	return string(buf)
}
