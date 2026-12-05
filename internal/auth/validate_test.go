package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"bluntcode/internal/forge"
)

type authRewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (t *authRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	clone.Host = t.target.Host
	return t.base.RoundTrip(clone)
}

func TestValidateRepositoryAndIdentityThroughAuthCredential(t *testing.T) {
	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("dev@example.test:bitbucket-user-token"))
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("Authorization") != expectedAuth {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/2.0/repositories/acme/api" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"full_name":"acme/api"}`))
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	httpClient := server.Client()
	httpClient.Transport = &authRewriteTransport{target: target, base: httpClient.Transport}

	credential := Credential{
		Host:   forge.HostBitbucket,
		Kind:   KindBitbucketUserToken,
		Email:  "dev@example.test",
		Token:  "bitbucket-user-token",
		Source: SourceEnvironment,
	}
	repo := forge.RepoRef{Host: forge.HostBitbucket, Owner: "acme", Repo: "api"}
	if err := ValidateRepository(context.Background(), credential, repo, httpClient); err != nil {
		t.Fatalf("ValidateRepository() = %v", err)
	}
	if len(paths) != 1 || paths[0] != "/2.0/repositories/acme/api" {
		t.Fatalf("request paths = %v", paths)
	}
	if strings.Contains(strings.ToLower(paths[0]), "user") {
		t.Fatalf("repository validation used identity endpoint: %v", paths)
	}
}

func TestLookupIdentityLeavesNoIdentityAsOptionalError(t *testing.T) {
	credential := Credential{
		Host:   forge.HostBitbucket,
		Kind:   KindBitbucketAccessToken,
		Token:  "bitbucket-access-token",
		Source: SourceEnvironment,
	}
	if _, err := LookupIdentity(context.Background(), credential, nil); !errors.Is(err, forge.ErrNoIdentity) {
		t.Fatalf("LookupIdentity() = %v, want ErrNoIdentity", err)
	}
}

func TestValidateRepositoryAndPRReadUsesRepoThenBoundedPRReadWithoutIdentity(t *testing.T) {
	expectedAuth := "Bearer bitbucket-gcm-access-token"
	var paths []string
	var prQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("Authorization") != expectedAuth {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/2.0/repositories/acme/api":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"full_name":"acme/api"}`))
		case "/2.0/repositories/acme/api/pullrequests":
			prQuery = r.URL.RawQuery
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"values":[]}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	httpClient := server.Client()
	httpClient.Transport = &authRewriteTransport{target: target, base: httpClient.Transport}

	credential := Credential{
		Host:   forge.HostBitbucket,
		Kind:   KindBitbucketAccessToken,
		Token:  "bitbucket-gcm-access-token",
		Source: SourceGCM,
	}
	repo := forge.RepoRef{Host: forge.HostBitbucket, Owner: "acme", Repo: "api"}
	if err := ValidateRepositoryAndPRRead(context.Background(), credential, repo, httpClient); err != nil {
		t.Fatalf("ValidateRepositoryAndPRRead() = %v", err)
	}
	wantPaths := []string{"/2.0/repositories/acme/api", "/2.0/repositories/acme/api/pullrequests"}
	if strings.Join(paths, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("request paths = %v, want %v", paths, wantPaths)
	}
	if prQuery != "pagelen=1&state=OPEN" {
		t.Fatalf("pull-request query = %q, want pagelen=1&state=OPEN", prQuery)
	}
	for _, path := range paths {
		if strings.Contains(strings.ToLower(path), "user") {
			t.Fatalf("repo-aware validation used an identity endpoint: %v", paths)
		}
	}
}
