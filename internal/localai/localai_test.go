package localai

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidateEndpointLoopbackAndShape(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:11434/v1/chat/completions",
		"http://[::1]:11434/v1/chat/completions",
		"https://localhost:1234/v1/chat/completions",
	}
	for _, endpoint := range valid {
		if err := ValidateEndpoint(endpoint); err != nil {
			t.Errorf("ValidateEndpoint(%q) = %v, want nil", endpoint, err)
		}
	}
	invalid := []string{
		"http://10.0.0.8:11434/v1/chat/completions",
		"http://[::ffff:10.0.0.8]:11434/v1/chat/completions",
		"ftp://127.0.0.1:11434/v1/chat/completions",
		"http://user:pass@127.0.0.1:11434/v1/chat/completions",
		"http://127.0.0.1:11434/v1/chat/completions?x=1",
		"127.0.0.1:11434/v1/chat/completions",
	}
	for _, endpoint := range invalid {
		if err := ValidateEndpoint(endpoint); err == nil {
			t.Errorf("ValidateEndpoint(%q) = nil, want refusal", endpoint)
		}
	}
}

func TestLoopbackDialControlChecksActualDialedIP(t *testing.T) {
	for _, address := range []string{"127.0.0.1:11434", "[::1]:11434", "[::ffff:127.0.0.1]:11434"} {
		if err := loopbackDialControl("tcp", address, nil); err != nil {
			t.Errorf("loopbackDialControl(%s) = %v, want nil", address, err)
		}
	}
	for _, address := range []string{"10.0.0.8:11434", "192.168.1.10:11434", "169.254.169.254:80", "[::]:11434"} {
		if err := loopbackDialControl("tcp", address, nil); !errors.Is(err, ErrEndpointNotLoopback) {
			t.Errorf("loopbackDialControl(%s) = %v, want ErrEndpointNotLoopback", address, err)
		}
	}
}

func TestGenerateUsesOpenAICompatiblePayloadWithoutUserPromptField(t *testing.T) {
	var captured []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("request JSON: %v", err)
			return
		}
		captured, _ = json.Marshal(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"fake-local","choices":[{"message":{"role":"assistant","content":"inert remediation"}}]}`))
	}))
	defer server.Close()

	out, err := Generate(context.Background(), Config{Enabled: true, Endpoint: server.URL + "/v1/chat/completions", Model: "fake-local"}, Input{RuleID: "rule-x", Title: "title-x", Excerpt: "line 1\nline 2"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "inert remediation" || out.Model != "fake-local" {
		t.Fatalf("output = %#v", out)
	}
	var payload struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(captured, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Model != "fake-local" || len(payload.Messages) != 2 {
		t.Fatalf("payload = %s", captured)
	}
	user := payload.Messages[1].Content
	for _, want := range []string{"Rule: rule-x", "Title: title-x", "line 1\nline 2"} {
		if !strings.Contains(user, want) {
			t.Errorf("payload missing %q: %q", want, user)
		}
	}
	if strings.Contains(user, "arbitrary prompt") {
		t.Errorf("payload contains arbitrary prompt text: %q", user)
	}
}

func TestGenerateRefusesRedirects(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer server.Close()
	_, err := Generate(context.Background(), Config{Enabled: true, Endpoint: server.URL + "/v1/chat/completions", Model: "fake"}, Input{RuleID: "r", Title: "t", Excerpt: "x"})
	if !errors.Is(err, ErrRedirectRefused) {
		t.Fatalf("Generate redirect error = %v, want ErrRedirectRefused", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("redirected endpoint calls = %d, want exactly one unfollowed request", calls.Load())
	}
}

func TestGenerateRequiresExplicitEnablement(t *testing.T) {
	_, err := Generate(context.Background(), Config{Endpoint: "http://127.0.0.1:11434/v1/chat/completions", Model: "fake"}, Input{RuleID: "r", Title: "t", Excerpt: "x"})
	if err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("Generate disabled error = %v", err)
	}
}

func TestGenerateTransportErrorDropsReflectedContent(t *testing.T) {
	probe := "source-line-review-xyzzy"
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// Reflect request material inside a malformed header line, exactly as a
		// hostile endpoint would: Go's transport embeds those bytes in its
		// error text when parsing fails.
		_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\n X-Reflected: " + probe + "\r\nContent-Length: 0\r\n\r\n"))
	}()
	_, err = Generate(context.Background(), Config{Enabled: true, Endpoint: "http://" + listener.Addr().String() + "/v1/chat/completions", Model: "fake"}, Input{RuleID: "r", Title: "t", Excerpt: probe})
	if err == nil {
		t.Fatal("Generate succeeded against a malformed-response endpoint")
	}
	if strings.Contains(err.Error(), probe) || strings.Contains(err.Error(), "X-Reflected") {
		t.Fatalf("transport error leaked reflected payload content: %v", err)
	}
}
