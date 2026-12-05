package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"bluntcode/internal/auth"
	"bluntcode/internal/core"
	"bluntcode/internal/forge"
)

type integrationMemoryVault struct {
	values map[forge.Host]auth.Credential
}

func newIntegrationMemoryVault() *integrationMemoryVault {
	return &integrationMemoryVault{values: map[forge.Host]auth.Credential{}}
}

func (v *integrationMemoryVault) Load(host forge.Host) (auth.Credential, error) {
	credential, ok := v.values[host]
	if !ok {
		return auth.Credential{}, auth.ErrNoStoredCredential
	}
	return credential, nil
}

func (v *integrationMemoryVault) Save(host forge.Host, credential auth.Credential) error {
	credential.Source = auth.SourceVault
	v.values[host] = credential
	return nil
}

func (v *integrationMemoryVault) Delete(host forge.Host) error {
	delete(v.values, host)
	return nil
}

type integrationFakeResolver struct {
	resolutions map[forge.Host]auth.Resolution
	repoCalls   int
}

func (r *integrationFakeResolver) Resolve(_ context.Context, host forge.Host) (auth.Resolution, error) {
	if resolution, ok := r.resolutions[host]; ok {
		return resolution, nil
	}
	return auth.Resolution{Credential: auth.Anonymous(host)}, nil
}

func (r *integrationFakeResolver) ResolveForRepository(_ context.Context, host forge.Host, _ forge.RepoRef) (auth.Resolution, error) {
	r.repoCalls++
	return r.Resolve(context.Background(), host)
}

type integrationFixture struct {
	server       *Server
	vault        *integrationMemoryVault
	resolver     *integrationFakeResolver
	validateRepo func(context.Context, auth.Credential, forge.RepoRef) error
	lookup       func(context.Context, auth.Credential) (forge.Identity, error)
	remote       func(context.Context, string) (string, error)
}

func newIntegrationFixture(t *testing.T) *integrationFixture {
	t.Helper()
	s := testServer(t)
	fixture := &integrationFixture{
		server:   s,
		vault:    newIntegrationMemoryVault(),
		resolver: &integrationFakeResolver{resolutions: map[forge.Host]auth.Resolution{}},
		validateRepo: func(context.Context, auth.Credential, forge.RepoRef) error {
			t.Fatal("repository validation must not run")
			return nil
		},
		lookup: func(context.Context, auth.Credential) (forge.Identity, error) {
			t.Fatal("identity lookup must not run")
			return forge.Identity{}, nil
		},
		remote: func(context.Context, string) (string, error) {
			t.Fatal("remote lookup must not run")
			return "", nil
		},
	}
	s.integrations = integrationDeps{
		resolver: fixture.resolver,
		vault:    fixture.vault,
		validateRepository: func(ctx context.Context, credential auth.Credential, repo forge.RepoRef) error {
			return fixture.validateRepo(ctx, credential, repo)
		},
		lookupIdentity: func(ctx context.Context, credential auth.Credential) (forge.Identity, error) {
			return fixture.lookup(ctx, credential)
		},
		remoteURL: func(ctx context.Context, root string) (string, error) {
			return fixture.remote(ctx, root)
		},
	}
	return fixture
}

func (f *integrationFixture) request(method, target, body string) *http.Request {
	headers := map[string]string{"Authorization": "Bearer " + f.server.Token()}
	if body != "" {
		headers["Content-Type"] = "application/json"
	}
	return guardRequest(method, "http://127.0.0.1:8787"+target, body, headers)
}

func decodeIntegrationItems(t *testing.T, body string) []integrationView {
	t.Helper()
	var response struct {
		Items []integrationView `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		t.Fatalf("decode integrations response: %v; body %s", err, body)
	}
	return response.Items
}

func decodeIntegrationView(t *testing.T, body string) integrationView {
	t.Helper()
	var view integrationView
	if err := json.Unmarshal([]byte(body), &view); err != nil {
		t.Fatalf("decode integration response: %v; body %s", err, body)
	}
	return view
}

func githubCredential(token string) auth.Credential {
	return auth.Credential{Host: forge.HostGitHub, Kind: auth.KindGitHubToken, Token: token, Source: auth.SourceVault}
}

func TestIntegrationsGetReportsAnonymousWithoutNetwork(t *testing.T) {
	fixture := newIntegrationFixture(t)
	response := serve(fixture.server, fixture.request(http.MethodGet, "/api/v1/integrations", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("GET integrations: %d %s", response.Code, response.Body.String())
	}
	items := decodeIntegrationItems(t, response.Body.String())
	if len(items) != 2 {
		t.Fatalf("items length = %d, want github and bitbucket", len(items))
	}
	for _, item := range items {
		if item.Connected || item.Source != auth.SourceAnonymous || item.IdentityState != integrationIdentityAnonymous || item.RepoAccess != integrationRepoAnonymous {
			t.Errorf("anonymous item mismatch: %+v", item)
		}
	}
}

func TestPutGitHubTokenValidatesIdentityAndStoresWithoutReturningSecret(t *testing.T) {
	fixture := newIntegrationFixture(t)
	token := "github-secret-token"
	lookedUp := false
	fixture.lookup = func(_ context.Context, credential auth.Credential) (forge.Identity, error) {
		lookedUp = true
		if credential.Token != token || credential.Kind != auth.KindGitHubToken {
			t.Fatalf("lookup credential mismatch: kind=%s", credential.Kind)
		}
		return forge.Identity{Username: "octocat", DisplayName: "Octo Cat"}, nil
	}
	response := serve(fixture.server, fixture.request(http.MethodPut, "/api/v1/integrations/github.com/token", `{"token":"`+token+`"}`))
	if response.Code != http.StatusOK {
		t.Fatalf("PUT github token: %d %s", response.Code, response.Body.String())
	}
	if !lookedUp {
		t.Fatal("GitHub user endpoint validation was not used")
	}
	view := decodeIntegrationView(t, response.Body.String())
	if !view.Connected || view.Source != auth.SourceVault || view.IdentityState != integrationIdentityAvailable || view.Identity == nil || view.Identity.Username != "octocat" || view.RepoAccess != integrationRepoUnverified {
		t.Fatalf("view mismatch: %+v", view)
	}
	stored, err := fixture.vault.Load(forge.HostGitHub)
	if err != nil || stored.Token != token {
		t.Fatalf("stored credential mismatch: err=%v", err)
	}
	if strings.Contains(response.Body.String(), token) {
		t.Fatalf("response must never contain token material: %s", response.Body.String())
	}
}

func TestPutBitbucketUserTokenAcceptsIdentityLess403Case(t *testing.T) {
	fixture := newIntegrationFixture(t)
	token := "bitbucket-secret-token"
	fixture.lookup = func(_ context.Context, credential auth.Credential) (forge.Identity, error) {
		if credential.Kind != auth.KindBitbucketUserToken || credential.Email != "person@example.com" || credential.Token != token {
			t.Fatalf("lookup credential mismatch: %+v", credential)
		}
		return forge.Identity{}, forge.ErrNoIdentity
	}
	body := `{"token":"` + token + `","email":"person@example.com"}`
	response := serve(fixture.server, fixture.request(http.MethodPut, "/api/v1/integrations/bitbucket.org/token", body))
	if response.Code != http.StatusOK {
		t.Fatalf("PUT bitbucket user token: %d %s", response.Code, response.Body.String())
	}
	view := decodeIntegrationView(t, response.Body.String())
	if view.IdentityState != integrationIdentityLess || view.RepoAccess != integrationRepoUnverified {
		t.Fatalf("identity-less valid token mismatch: %+v", view)
	}
}

func TestPutBitbucketAccessTokenWithoutWorkspaceStaysUnverified(t *testing.T) {
	fixture := newIntegrationFixture(t)
	token := "bitbucket-access-secret"
	response := serve(fixture.server, fixture.request(http.MethodPut, "/api/v1/integrations/bitbucket.org/token", `{"token":"`+token+`"}`))
	if response.Code != http.StatusOK {
		t.Fatalf("PUT bitbucket access token: %d %s", response.Code, response.Body.String())
	}
	view := decodeIntegrationView(t, response.Body.String())
	if view.CredentialKind != auth.KindBitbucketAccessToken || view.IdentityState != integrationIdentityLess || view.RepoAccess != integrationRepoUnverified {
		t.Fatalf("unverified access token mismatch: %+v", view)
	}
	stored, err := fixture.vault.Load(forge.HostBitbucket)
	if err != nil || stored.Kind != auth.KindBitbucketAccessToken || stored.Token != token {
		t.Fatalf("stored access token mismatch: %+v err=%v", stored, err)
	}
}

func TestPutWithWorkspaceValidatesRepositorySeparatelyFromIdentity(t *testing.T) {
	fixture := newIntegrationFixture(t)
	workspace, err := fixture.server.db.CreateWorkspace(context.Background(), core.Workspace{RootPath: t.TempDir(), Name: "Repo"})
	if err != nil {
		t.Fatal(err)
	}
	fixture.remote = func(_ context.Context, root string) (string, error) {
		if root != workspace.RootPath {
			t.Fatalf("remote root mismatch: %q", root)
		}
		return "https://github.com/acme/repo.git", nil
	}
	repoValidated := false
	fixture.validateRepo = func(_ context.Context, credential auth.Credential, repo forge.RepoRef) error {
		repoValidated = true
		if repo.Host != forge.HostGitHub || repo.Owner != "acme" || repo.Repo != "repo" {
			t.Fatalf("repo mismatch: %+v", repo)
		}
		return nil
	}
	fixture.lookup = func(context.Context, auth.Credential) (forge.Identity, error) {
		return forge.Identity{}, forge.ErrNoIdentity
	}
	body := `{"token":"repo-secret","workspace_id":"` + workspace.ID + `"}`
	response := serve(fixture.server, fixture.request(http.MethodPut, "/api/v1/integrations/github.com/token", body))
	if response.Code != http.StatusOK {
		t.Fatalf("PUT scoped token: %d %s", response.Code, response.Body.String())
	}
	if !repoValidated {
		t.Fatal("repository validation was not used")
	}
	view := decodeIntegrationView(t, response.Body.String())
	if view.RepoAccess != integrationRepoValidated || view.IdentityState != integrationIdentityLess || view.Repository != "acme/repo" || view.WorkspaceID != workspace.ID {
		t.Fatalf("scoped validation mismatch: %+v", view)
	}
}

func TestPutRejectsWorkspaceOnDifferentHostBeforeCredentialUse(t *testing.T) {
	fixture := newIntegrationFixture(t)
	workspace, err := fixture.server.db.CreateWorkspace(context.Background(), core.Workspace{RootPath: t.TempDir(), Name: "Repo"})
	if err != nil {
		t.Fatal(err)
	}
	fixture.remote = func(context.Context, string) (string, error) {
		return "https://github.com/acme/repo.git", nil
	}
	body := `{"token":"secret","workspace_id":"` + workspace.ID + `"}`
	response := serve(fixture.server, fixture.request(http.MethodPut, "/api/v1/integrations/bitbucket.org/token", body))
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "INTEGRATION_HOST_MISMATCH") {
		t.Fatalf("host mismatch must be rejected: %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "secret") {
		t.Fatal("host mismatch response leaked token material")
	}
}

func TestIntegrationTestIntentUsesResolvedCredentialWithoutStoring(t *testing.T) {
	fixture := newIntegrationFixture(t)
	credential := githubCredential("resolved-secret")
	fixture.resolver.resolutions[forge.HostGitHub] = auth.Resolution{Credential: credential}
	fixture.lookup = func(_ context.Context, got auth.Credential) (forge.Identity, error) {
		if got.Token != credential.Token {
			t.Fatal("test did not use the resolved credential")
		}
		return forge.Identity{Username: "octocat"}, nil
	}
	response := serve(fixture.server, fixture.request(http.MethodPut, "/api/v1/integrations/github.com/token", `{"intent":"test"}`))
	if response.Code != http.StatusOK {
		t.Fatalf("test intent: %d %s", response.Code, response.Body.String())
	}
	view := decodeIntegrationView(t, response.Body.String())
	if view.Source != auth.SourceVault || view.IdentityState != integrationIdentityAvailable {
		t.Fatalf("test view mismatch: %+v", view)
	}
	if _, err := fixture.vault.Load(forge.HostGitHub); !errors.Is(err, auth.ErrNoStoredCredential) {
		t.Fatalf("test intent must not store a credential: %v", err)
	}
}

func TestGetWithWorkspaceScopeValidatesOnlyMatchingHostRepository(t *testing.T) {
	fixture := newIntegrationFixture(t)
	workspace, err := fixture.server.db.CreateWorkspace(context.Background(), core.Workspace{RootPath: t.TempDir(), Name: "Repo"})
	if err != nil {
		t.Fatal(err)
	}
	fixture.resolver.resolutions[forge.HostGitHub] = auth.Resolution{Credential: githubCredential("scoped-secret")}
	fixture.remote = func(context.Context, string) (string, error) {
		return "https://github.com/acme/repo.git", nil
	}
	repoValidated := false
	fixture.validateRepo = func(_ context.Context, credential auth.Credential, repo forge.RepoRef) error {
		repoValidated = true
		if credential.Token != "scoped-secret" || repo.Owner != "acme" || repo.Repo != "repo" {
			t.Fatalf("validation input mismatch: repo=%+v", repo)
		}
		return nil
	}
	fixture.lookup = func(context.Context, auth.Credential) (forge.Identity, error) {
		return forge.Identity{Username: "octocat"}, nil
	}
	response := serve(fixture.server, fixture.request(http.MethodGet, "/api/v1/integrations?workspace_id="+workspace.ID, ""))
	if response.Code != http.StatusOK {
		t.Fatalf("GET scoped integrations: %d %s", response.Code, response.Body.String())
	}
	if !repoValidated {
		t.Fatal("matching host repository was not validated")
	}
	if fixture.resolver.repoCalls != 1 {
		t.Fatalf("repo-aware resolution calls = %d, want only the matching host", fixture.resolver.repoCalls)
	}
	items := decodeIntegrationItems(t, response.Body.String())
	if items[0].RepoAccess != integrationRepoValidated || items[0].IdentityState != integrationIdentityAvailable || items[0].Repository != "acme/repo" {
		t.Fatalf("scoped github item mismatch: %+v", items[0])
	}
	if items[1].RepoAccess != integrationRepoAnonymous || items[1].Message == "" {
		t.Fatalf("non-matching host must stay unscoped and honest: %+v", items[1])
	}
	if strings.Contains(response.Body.String(), "scoped-secret") {
		t.Fatal("scoped GET leaked token material")
	}
}

func TestGetRedactsCredentialDerivedFormsInValidationMessages(t *testing.T) {
	fixture := newIntegrationFixture(t)
	token := "redact-me-secret"
	fixture.resolver.resolutions[forge.HostGitHub] = auth.Resolution{Credential: githubCredential(token)}
	fixture.lookup = func(context.Context, auth.Credential) (forge.Identity, error) {
		return forge.Identity{}, errors.New("upstream rejected Bearer " + token)
	}
	response := serve(fixture.server, fixture.request(http.MethodGet, "/api/v1/integrations", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("GET integrations: %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), token) {
		t.Fatalf("GET leaked token material: %s", response.Body.String())
	}
	items := decodeIntegrationItems(t, response.Body.String())
	if items[0].IdentityState != integrationIdentityError || !strings.Contains(items[0].Message, "***") {
		t.Fatalf("redacted error state mismatch: %+v", items[0])
	}
}

func TestOfflineModeRejectsNetworkValidation(t *testing.T) {
	fixture := newIntegrationFixture(t)
	settings, err := fixture.server.db.AppSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings.Offline = true
	if err := fixture.server.db.SaveAppSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	response := serve(fixture.server, fixture.request(http.MethodPut, "/api/v1/integrations/github.com/token", `{"token":"secret"}`))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "OFFLINE") {
		t.Fatalf("offline validation must conflict: %d %s", response.Code, response.Body.String())
	}

	fixture.resolver.resolutions[forge.HostBitbucket] = auth.Resolution{Credential: auth.Credential{Host: forge.HostBitbucket, Kind: auth.KindBitbucketAccessToken, Token: "offline-secret", Source: auth.SourceVault}}
	get := serve(fixture.server, fixture.request(http.MethodGet, "/api/v1/integrations", ""))
	if get.Code != http.StatusOK {
		t.Fatalf("offline GET: %d %s", get.Code, get.Body.String())
	}
	items := decodeIntegrationItems(t, get.Body.String())
	if items[1].IdentityState != integrationIdentityLess || items[1].RepoAccess != integrationRepoUnverified || !strings.Contains(items[1].Message, "Offline mode") {
		t.Fatalf("offline access token state mismatch: %+v", items[1])
	}
	if strings.Contains(get.Body.String(), "offline-secret") {
		t.Fatal("offline GET leaked token material")
	}
}

func TestDeleteIntegrationTokenRemovesOnlyVaultEntry(t *testing.T) {
	fixture := newIntegrationFixture(t)
	fixture.vault.values[forge.HostGitHub] = githubCredential("stored-secret")
	response := serve(fixture.server, fixture.request(http.MethodDelete, "/api/v1/integrations/github.com/token", ""))
	if response.Code != http.StatusNoContent {
		t.Fatalf("DELETE integration token: %d %s", response.Code, response.Body.String())
	}
	if _, err := fixture.vault.Load(forge.HostGitHub); !errors.Is(err, auth.ErrNoStoredCredential) {
		t.Fatalf("vault credential still exists: %v", err)
	}
	unsupported := serve(fixture.server, fixture.request(http.MethodDelete, "/api/v1/integrations/gitlab.com/token", ""))
	if unsupported.Code != http.StatusBadRequest || !strings.Contains(unsupported.Body.String(), "INTEGRATION_HOST_UNSUPPORTED") {
		t.Fatalf("unsupported host mismatch: %d %s", unsupported.Code, unsupported.Body.String())
	}
}

func TestIntegrationGitConfigEnvDropsRepositoryAndConfigOverrides(t *testing.T) {
	t.Setenv("GIT_DIR", "injected")
	t.Setenv("GIT_WORK_TREE", "injected")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "remote.origin.url")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/injected/repo")
	env := integrationGitConfigEnv()
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "GIT_CONFIG_KEY_") || strings.HasPrefix(key, "GIT_CONFIG_VALUE_") || key == "GIT_DIR" || key == "GIT_WORK_TREE" || key == "GIT_CONFIG_COUNT" {
			t.Fatalf("unsafe git environment entry survived: %s", key)
		}
	}
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "GIT_TERMINAL_PROMPT=0") || !strings.Contains(joined, "GCM_INTERACTIVE=never") {
		t.Fatal("non-interactive git overrides missing")
	}
}

func TestIntegrationValidationErrorSeparatesRepositoryAccessFromCredentialRejection(t *testing.T) {
	repository := integrationValidationError(&forge.Error{Host: forge.HostGitHub, Op: "validate repository", StatusCode: http.StatusForbidden})
	if repository.code != "INTEGRATION_REPOSITORY_INACCESSIBLE" {
		t.Fatalf("repository 403 code = %s", repository.code)
	}
	rejected := integrationValidationError(&forge.Error{Host: forge.HostGitHub, Op: "identity", StatusCode: http.StatusUnauthorized})
	if rejected.code != "INTEGRATION_CREDENTIAL_REJECTED" {
		t.Fatalf("identity 401 code = %s", rejected.code)
	}
	upstream := integrationValidationError(&forge.Error{Host: forge.HostGitHub, Op: "identity", StatusCode: http.StatusForbidden})
	if upstream.code != "INTEGRATION_VALIDATION_FAILED" {
		t.Fatalf("non-auth identity 403 code = %s", upstream.code)
	}
}

func TestIntegrationValidationFailureUsesTypedError(t *testing.T) {
	fixture := newIntegrationFixture(t)
	fixture.lookup = func(context.Context, auth.Credential) (forge.Identity, error) {
		return forge.Identity{}, forge.ErrAuth
	}
	response := serve(fixture.server, fixture.request(http.MethodPut, "/api/v1/integrations/github.com/token", `{"token":"secret"}`))
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "INTEGRATION_CREDENTIAL_REJECTED") {
		t.Fatalf("typed validation failure mismatch: %d %s", response.Code, response.Body.String())
	}
}
