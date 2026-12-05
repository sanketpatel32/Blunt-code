package forge

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestValidateRepositoryUsesRepositoryEndpointAndCredentialWireFormat(t *testing.T) {
	tests := []struct {
		name       string
		host       Host
		credential Credential
		wantPath   string
		wantAuth   string
	}{
		{
			name:       "github bearer",
			host:       HostGitHub,
			credential: Credential{Kind: CredentialBearer, Token: "github-repository-token"},
			wantPath:   "/repos/acme/api",
			wantAuth:   "Bearer github-repository-token",
		},
		{
			name:       "bitbucket user basic",
			host:       HostBitbucket,
			credential: Credential{Kind: CredentialBasic, Username: "dev@example.test", Token: "bitbucket-user-token"},
			wantPath:   "/2.0/repositories/acme/api",
			wantAuth:   "Basic " + base64.StdEncoding.EncodeToString([]byte("dev@example.test:bitbucket-user-token")),
		},
		{
			name:       "bitbucket access bearer",
			host:       HostBitbucket,
			credential: Credential{Kind: CredentialBearer, Token: "bitbucket-access-token"},
			wantPath:   "/2.0/repositories/acme/api",
			wantAuth:   "Bearer bitbucket-access-token",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client, transport := newTestForge(t, tc.host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					writeJSON(w, http.StatusNotFound, `{"error":"wrong path"}`)
					return
				}
				writeJSON(w, http.StatusOK, `{"full_name":"acme/api"}`)
			}), tc.credential)
			validator, ok := client.(RepositoryValidator)
			if !ok {
				t.Fatalf("%T does not implement RepositoryValidator", client)
			}
			repo := RepoRef{Host: tc.host, Owner: "acme", Repo: "api"}
			if err := validator.ValidateRepository(context.Background(), repo); err != nil {
				t.Fatalf("ValidateRepository() = %v", err)
			}
			requests := transport.snapshot()
			if len(requests) != 1 {
				t.Fatalf("requests = %d, want exactly one repository request", len(requests))
			}
			if requests[0].Authorization != tc.wantAuth {
				t.Fatalf("Authorization = %q, want %q", requests[0].Authorization, tc.wantAuth)
			}
			if strings.Contains(strings.ToLower(requests[0].Path), "user") {
				t.Fatalf("repository validation used an identity endpoint: %s", requests[0].Path)
			}
		})
	}
}

func TestRepositoryValidationIsDistinctFromOptionalIdentity(t *testing.T) {
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2.0/repositories/acme/api" {
			writeJSON(w, http.StatusNotFound, `{"error":"wrong path"}`)
			return
		}
		writeJSON(w, http.StatusOK, `{"full_name":"acme/api"}`)
	}), Credential{Kind: CredentialBearer, Token: "bitbucket-access-token"})
	validator := client.(RepositoryValidator)
	repo := RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "api"}
	if err := validator.ValidateRepository(context.Background(), repo); err != nil {
		t.Fatalf("ValidateRepository() = %v", err)
	}
	if _, err := client.Identity(context.Background()); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("Identity() = %v, want ErrNoIdentity", err)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("identity-less validation made %d requests, want only the repository request", got)
	}
}

func TestValidateRepositoryRejectsMismatchedRepositoryPayload(t *testing.T) {
	client, _ := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"full_name":"acme/other"}`)
	}), Credential{Kind: CredentialBearer, Token: "github-repository-token"})
	validator := client.(RepositoryValidator)
	repo := RepoRef{Host: HostGitHub, Owner: "acme", Repo: "api"}
	if err := validator.ValidateRepository(context.Background(), repo); !errors.Is(err, ErrProtocol) {
		t.Fatalf("ValidateRepository() = %v, want ErrProtocol", err)
	}
}

func TestValidatePullRequestReadUsesOneBoundedOpenPageWithoutIdentity(t *testing.T) {
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2.0/repositories/acme/api/pullrequests" {
			writeJSON(w, http.StatusNotFound, `{"error":"wrong path"}`)
			return
		}
		writeJSON(w, http.StatusOK, `{"values":[]}`)
	}), Credential{Kind: CredentialBearer, Token: "bitbucket-access-token"})
	validator, ok := client.(PullRequestReadValidator)
	if !ok {
		t.Fatalf("%T does not implement PullRequestReadValidator", client)
	}
	repo := RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "api"}
	if err := validator.ValidatePullRequestRead(context.Background(), repo); err != nil {
		t.Fatalf("ValidatePullRequestRead() = %v", err)
	}
	requests := transport.snapshot()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want one bounded pull-request request", len(requests))
	}
	if requests[0].RawQuery != "pagelen=1&state=OPEN" {
		t.Fatalf("query = %q, want pagelen=1&state=OPEN", requests[0].RawQuery)
	}
	if requests[0].Authorization != "Bearer bitbucket-access-token" {
		t.Fatalf("Authorization = %q", requests[0].Authorization)
	}
	if strings.Contains(strings.ToLower(requests[0].Path), "user") {
		t.Fatalf("pull-request validation used an identity endpoint: %s", requests[0].Path)
	}
}
