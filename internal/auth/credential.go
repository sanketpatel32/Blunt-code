// Package auth resolves forge credentials for REST and git without exposing
// token material to callers' logs, arguments, or unrelated persistence.
package auth

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unicode"

	"bluntcode/internal/forge"
)

// Source identifies where a credential came from. The order of these values
// is the chain order in the roadmap: env, vault, gh, GCM, then anonymous.
type Source string

const (
	SourceEnvironment Source = "env"
	SourceVault       Source = "vault"
	SourceGitHubCLI   Source = "gh"
	SourceGCM         Source = "gcm"
	SourceAnonymous   Source = "anonymous"
)

// Kind is the credential kind. It is more specific than the REST wire kind:
// Bitbucket user API tokens and access tokens are both possible Bearer/Basic
// shapes depending on the transport, but their git usernames differ.
type Kind string

const (
	KindAnonymous            Kind = "anonymous"
	KindGitHubToken          Kind = "github_token"
	KindBitbucketUserToken   Kind = "bitbucket_user_api_token"
	KindBitbucketAccessToken Kind = "bitbucket_access_token"
)

// Credential is a resolved forge credential. Token remains in memory only;
// Stringer output is deliberately not implemented because printing the zero
// value is safer than printing a partially redacted credential by convention.
type Credential struct {
	Host   forge.Host
	Kind   Kind
	Email  string
	Token  string
	Source Source
}

// Anonymous returns the final fallback credential for a host.
func Anonymous(host forge.Host) Credential {
	return Credential{Host: host, Kind: KindAnonymous, Source: SourceAnonymous}
}

// Validate rejects malformed credentials without echoing secret values in its
// errors. Empty surrounding whitespace is rejected rather than repaired so a
// persisted credential is exactly the credential the user supplied.
func (c Credential) Validate() error {
	if c.Host != forge.HostGitHub && c.Host != forge.HostBitbucket {
		return fmt.Errorf("unsupported forge host %q", c.Host)
	}
	if c.Kind == KindAnonymous {
		if c.Email != "" || c.Token != "" {
			return fmt.Errorf("anonymous credential must not carry identity or token material")
		}
		return nil
	}
	if !validKindForHost(c.Host, c.Kind) {
		return fmt.Errorf("credential kind %q is not valid for %s", c.Kind, c.Host)
	}
	if err := validateExactSecret("token", c.Token); err != nil {
		return err
	}
	if c.Kind == KindBitbucketUserToken {
		if err := validateExactText("Bitbucket email", c.Email); err != nil {
			return err
		}
	} else if c.Email != "" {
		return fmt.Errorf("email is only valid for a Bitbucket user API token")
	}
	return nil
}

func validKindForHost(host forge.Host, kind Kind) bool {
	switch host {
	case forge.HostGitHub:
		return kind == KindGitHubToken
	case forge.HostBitbucket:
		return kind == KindBitbucketUserToken || kind == KindBitbucketAccessToken
	default:
		return false
	}
}

func validateExactSecret(label, value string) error {
	if value == "" {
		return fmt.Errorf("%s is required", label)
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("%s must not have surrounding whitespace", label)
	}
	return validateNoWhitespaceOrControl(label, value)
}

func validateExactText(label, value string) error {
	if value == "" {
		return fmt.Errorf("%s is required", label)
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("%s must not have surrounding whitespace", label)
	}
	return validateNoWhitespaceOrControl(label, value)
}

func validateNoWhitespaceOrControl(label, value string) error {
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("%s must not contain whitespace or control characters", label)
		}
	}
	return nil
}

// ForgeCredential converts the chain credential into the P1 REST client
// contract. GitHub tokens and Bitbucket access tokens are Bearer credentials;
// Bitbucket user API tokens use Basic email:token authentication.
func (c Credential) ForgeCredential() forge.Credential {
	switch c.Kind {
	case KindGitHubToken, KindBitbucketAccessToken:
		return forge.Credential{Kind: forge.CredentialBearer, Token: c.Token}
	case KindBitbucketUserToken:
		return forge.Credential{Kind: forge.CredentialBasic, Username: c.Email, Token: c.Token}
	default:
		return forge.Credential{Kind: forge.CredentialAnonymous}
	}
}

// GitAuthHeader returns the complete Authorization header value for
// http.extraHeader. The static usernames are part of the hosts' git wire
// contracts and deliberately are not the user's account/email.
func (c Credential) GitAuthHeader() string {
	username := ""
	switch c.Kind {
	case KindGitHubToken:
		username = "x-access-token"
	case KindBitbucketUserToken:
		username = "x-bitbucket-api-token-auth"
	case KindBitbucketAccessToken:
		username = "x-token-auth"
	default:
		return ""
	}
	pair := username + ":" + c.Token
	return "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(pair))
}

// RedactionValues returns every derived form that may appear in a process or
// forge error. Values are ordered longest-first by redact.Credentials.
func (c Credential) RedactionValues() []string {
	if c.Token == "" {
		return nil
	}
	values := []string{c.Token, "Bearer " + c.Token}
	for _, username := range c.gitUsernames() {
		pair := username + ":" + c.Token
		encoded := base64.StdEncoding.EncodeToString([]byte(pair))
		values = append(values, pair, encoded, "Basic "+encoded, "Authorization: Basic "+encoded)
	}
	if c.Email != "" {
		pair := c.Email + ":" + c.Token
		encoded := base64.StdEncoding.EncodeToString([]byte(pair))
		values = append(values, pair, encoded, "Basic "+encoded, "Authorization: Basic "+encoded)
	}
	return values
}

func (c Credential) gitUsernames() []string {
	switch c.Kind {
	case KindGitHubToken:
		return []string{"x-access-token"}
	case KindBitbucketUserToken:
		return []string{"x-bitbucket-api-token-auth"}
	case KindBitbucketAccessToken:
		return []string{"x-token-auth"}
	default:
		return nil
	}
}

// KindLabel is the user-facing credential description; it carries no secret.
func (c Credential) KindLabel() string {
	switch c.Kind {
	case KindGitHubToken:
		return "GitHub token"
	case KindBitbucketUserToken:
		return "Bitbucket user API token"
	case KindBitbucketAccessToken:
		return "Bitbucket access token"
	default:
		return "anonymous"
	}
}
