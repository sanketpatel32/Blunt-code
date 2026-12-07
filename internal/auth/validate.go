package auth

import (
	"context"
	"fmt"
	"net/http"

	"bluntcode/internal/forge"
)

// NewForgeClient converts a resolved chain credential into the read-only P1
// forge client. The credential is passed in memory only.
func NewForgeClient(credential Credential, httpClient *http.Client) (forge.Forge, error) {
	return NewCachedForgeClient(credential, httpClient, nil)
}

// NewCachedForgeClient is NewForgeClient whose GitHub pull request list
// calls revalidate through etags (nil disables the cache).
func NewCachedForgeClient(credential Credential, httpClient *http.Client, etags *forge.ETagCache) (forge.Forge, error) {
	if err := credential.Validate(); err != nil {
		return nil, err
	}
	cfg := forge.ClientConfig{Credential: credential.ForgeCredential(), HTTPClient: httpClient, ETags: etags}
	switch credential.Host {
	case forge.HostGitHub:
		return forge.NewGitHub(cfg)
	case forge.HostBitbucket:
		return forge.NewBitbucket(cfg)
	default:
		return nil, fmt.Errorf("unsupported forge host %q", credential.Host)
	}
}

// ValidateRepository checks access with a repository request against the
// linked repository. It intentionally does not prove or require identity.
func ValidateRepository(ctx context.Context, credential Credential, repo forge.RepoRef, httpClient *http.Client) error {
	client, err := NewForgeClient(credential, httpClient)
	if err != nil {
		return err
	}
	validator, ok := client.(forge.RepositoryValidator)
	if !ok {
		return fmt.Errorf("%s client does not implement repository validation", credential.Host)
	}
	return validator.ValidateRepository(ctx, repo)
}

// ValidateRepositoryAndPRRead checks the linked repository and one bounded
// pull-request read. It is the minimum repo-aware proof needed when a helper
// returns an ambiguous Bitbucket credential. Identity remains optional and is
// not queried.
func ValidateRepositoryAndPRRead(ctx context.Context, credential Credential, repo forge.RepoRef, httpClient *http.Client) error {
	client, err := NewForgeClient(credential, httpClient)
	if err != nil {
		return err
	}
	repositoryValidator, ok := client.(forge.RepositoryValidator)
	if !ok {
		return fmt.Errorf("%s client does not implement repository validation", credential.Host)
	}
	prValidator, ok := client.(forge.PullRequestReadValidator)
	if !ok {
		return fmt.Errorf("%s client does not implement bounded pull-request validation", credential.Host)
	}
	if err := repositoryValidator.ValidateRepository(ctx, repo); err != nil {
		return err
	}
	return prValidator.ValidatePullRequestRead(ctx, repo)
}

// LookupIdentity is the optional identity capability used only for Mine and
// Review filters. ErrNoIdentity is an expected result, not a repo-access
// failure; ValidateRepository is the required repository check.
func LookupIdentity(ctx context.Context, credential Credential, httpClient *http.Client) (forge.Identity, error) {
	client, err := NewForgeClient(credential, httpClient)
	if err != nil {
		return forge.Identity{}, err
	}
	return client.Identity(ctx)
}
