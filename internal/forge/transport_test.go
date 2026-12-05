package forge

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestProtocolErrorRedactsCredentialBeforeTruncation(t *testing.T) {
	token := "token-that-must-not-leak-even-when-truncated"
	padding := strings.Repeat("x", maxErrorBodyChars)
	client, _ := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"message":"`+padding+token+`"`)
	}), Credential{Kind: CredentialBearer, Token: token})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7)
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("GetPR() error = %v, want ErrProtocol", err)
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), token[:20]) {
		t.Fatalf("error leaked credential material: %q", err.Error())
	}
}

func TestLongRetryAfterIsReturnedWithoutImmediateRetry(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		writeJSON(w, http.StatusTooManyRequests, `{"message":"rate limited"}`)
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7)
	var forgeErr *Error
	if !errors.As(err, &forgeErr) {
		t.Fatalf("GetPR() error type = %T, want *Error", err)
	}
	if forgeErr.RetryAfter != 120*time.Second {
		t.Fatalf("RetryAfter = %v, want 120s", forgeErr.RetryAfter)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("long Retry-After was retried immediately: requests = %d, want 1", got)
	}
}

func TestInvalidRepoRefDoesNotReachTransport(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid repository reference reached transport")
		writeJSON(w, http.StatusOK, `{}`)
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: ".."}, 7)
	if err == nil {
		t.Fatal("GetPR() accepted an invalid repository segment")
	}
	if got := len(transport.snapshot()); got != 0 {
		t.Fatalf("requests = %d, want 0", got)
	}
}
