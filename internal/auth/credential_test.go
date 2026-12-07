package auth

import (
	"encoding/base64"
	"testing"

	"bluntcode/internal/forge"
)

func TestCredentialWireFormats(t *testing.T) {
	tests := []struct {
		name       string
		credential Credential
		restKind   forge.CredentialKind
		restUser   string
		gitUser    string
	}{
		{
			name:       "github token",
			credential: Credential{Host: forge.HostGitHub, Kind: KindGitHubToken, Token: "github-test-token"},
			restKind:   forge.CredentialBearer,
			gitUser:    "x-access-token",
		},
		{
			name: "bitbucket user api token",
			credential: Credential{
				Host:  forge.HostBitbucket,
				Kind:  KindBitbucketUserToken,
				Email: "dev@example.test",
				Token: "bitbucket-user-test-token",
			},
			restKind: forge.CredentialBasic,
			restUser: "dev@example.test",
			gitUser:  "x-bitbucket-api-token-auth",
		},
		{
			name:       "bitbucket access token",
			credential: Credential{Host: forge.HostBitbucket, Kind: KindBitbucketAccessToken, Token: "bitbucket-access-test-token"},
			restKind:   forge.CredentialBearer,
			gitUser:    "x-token-auth",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.credential.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			rest := tc.credential.ForgeCredential()
			if rest.Kind != tc.restKind || rest.Username != tc.restUser || rest.Token != tc.credential.Token {
				t.Fatalf("ForgeCredential() = %#v", rest)
			}
			pair := tc.gitUser + ":" + tc.credential.Token
			wantGit := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(pair))
			if got := tc.credential.GitAuthHeader(); got != wantGit {
				t.Fatalf("GitAuthHeader() = %q, want %q", got, wantGit)
			}
		})
	}
}

func TestAnonymousWireFormats(t *testing.T) {
	credential := Anonymous(forge.HostGitHub)
	if err := credential.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	if got := credential.ForgeCredential(); got.Kind != forge.CredentialAnonymous || got.Token != "" || got.Username != "" {
		t.Fatalf("ForgeCredential() = %#v", got)
	}
	if got := credential.GitAuthHeader(); got != "" {
		t.Fatalf("GitAuthHeader() = %q, want empty", got)
	}
}

func TestCredentialValidateRejectsUnsafeExactValues(t *testing.T) {
	tests := []struct {
		name       string
		credential Credential
	}{
		{"empty token", Credential{Host: forge.HostGitHub, Kind: KindGitHubToken}},
		{"surrounding whitespace", Credential{Host: forge.HostGitHub, Kind: KindGitHubToken, Token: " token "}},
		{"embedded whitespace", Credential{Host: forge.HostGitHub, Kind: KindGitHubToken, Token: "tok en"}},
		{"wrong host kind", Credential{Host: forge.HostGitHub, Kind: KindBitbucketAccessToken, Token: "token"}},
		{"missing bitbucket email", Credential{Host: forge.HostBitbucket, Kind: KindBitbucketUserToken, Token: "token"}},
		{"unexpected email", Credential{Host: forge.HostGitHub, Kind: KindGitHubToken, Email: "dev@example.test", Token: "token"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.credential.Validate(); err == nil {
				t.Fatal("Validate() succeeded for a malformed credential")
			}
		})
	}
}
