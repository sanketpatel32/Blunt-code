package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/forge"
)

type memoryVault struct {
	credentials map[forge.Host]Credential
	err         error
	loads       int
}

func (v *memoryVault) Load(host forge.Host) (Credential, error) {
	v.loads++
	if v.err != nil {
		return Credential{}, v.err
	}
	credential, ok := v.credentials[host]
	if !ok {
		return Credential{}, ErrNoStoredCredential
	}
	return credential, nil
}

func (v *memoryVault) Save(host forge.Host, credential Credential) error {
	if v.credentials == nil {
		v.credentials = map[forge.Host]Credential{}
	}
	v.credentials[host] = credential
	return nil
}

func (v *memoryVault) Delete(host forge.Host) error {
	delete(v.credentials, host)
	return nil
}

type recordedCommand struct {
	name        string
	args        []string
	stdin       string
	env         []string
	hasDeadline bool
}

type fakeRunner struct {
	calls   []recordedCommand
	handler func(CommandRequest) (CommandResult, error)
}

func (r *fakeRunner) run(ctx context.Context, req CommandRequest) (CommandResult, error) {
	_, hasDeadline := ctx.Deadline()
	r.calls = append(r.calls, recordedCommand{
		name:        req.Name,
		args:        append([]string(nil), req.Args...),
		stdin:       string(req.Stdin),
		env:         append([]string(nil), req.Env...),
		hasDeadline: hasDeadline,
	})
	if r.handler == nil {
		return CommandResult{ExitCode: 1}, nil
	}
	return r.handler(req)
}

func envLookup(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func testChain(env map[string]string, vault Vault, runner *fakeRunner) *Chain {
	return &Chain{
		LookupEnv:      envLookup(env),
		Vault:          vault,
		VaultAvailable: true,
		Runner:         runner.run,
		GHTimeout:      200 * time.Millisecond,
		GCMTimeout:     200 * time.Millisecond,
	}
}

func emptyVault() *memoryVault {
	return &memoryVault{credentials: map[forge.Host]Credential{}}
}

func attemptSources(resolution Resolution) []Source {
	out := make([]Source, len(resolution.Attempts))
	for i, attempt := range resolution.Attempts {
		out[i] = attempt.Source
	}
	return out
}

func resolveForTest(t *testing.T, chain *Chain, host forge.Host) Resolution {
	t.Helper()
	resolution, err := chain.Resolve(context.Background(), host)
	if err != nil {
		t.Fatalf("Resolve() = %v", err)
	}
	return resolution
}

func resolveRepoForTest(t *testing.T, chain *Chain, host forge.Host, repo forge.RepoRef) Resolution {
	t.Helper()
	resolution, err := chain.ResolveForRepository(context.Background(), host, repo)
	if err != nil {
		t.Fatalf("ResolveForRepository() = %v", err)
	}
	return resolution
}

func TestResolveChainOrderGitHub(t *testing.T) {
	vaultWithToken := func() *memoryVault {
		return &memoryVault{credentials: map[forge.Host]Credential{
			forge.HostGitHub: {Kind: KindGitHubToken, Token: "vault-github-token"},
		}}
	}
	runnerWithTokens := func() *fakeRunner {
		return &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
			switch req.Name {
			case "gh":
				return CommandResult{Stdout: []byte("gh-cli-token\n")}, nil
			case "git":
				return CommandResult{Stdout: []byte("username=hubot\npassword=gcm-token\n")}, nil
			default:
				return CommandResult{ExitCode: 1}, nil
			}
		}}
	}

	tests := []struct {
		name        string
		env         map[string]string
		vault       *memoryVault
		wantSource  Source
		wantToken   string
		wantSources []Source
		wantCalls   []string
	}{
		{
			name:        "GH_TOKEN first",
			env:         map[string]string{"GH_TOKEN": "gh-env-token", "GITHUB_TOKEN": "github-env-token"},
			vault:       vaultWithToken(),
			wantSource:  SourceEnvironment,
			wantToken:   "gh-env-token",
			wantSources: []Source{SourceEnvironment},
		},
		{
			name:        "GITHUB_TOKEN second inside env provider",
			env:         map[string]string{"GITHUB_TOKEN": "github-env-token"},
			vault:       vaultWithToken(),
			wantSource:  SourceEnvironment,
			wantToken:   "github-env-token",
			wantSources: []Source{SourceEnvironment},
		},
		{
			name:        "vault before gh",
			env:         map[string]string{},
			vault:       vaultWithToken(),
			wantSource:  SourceVault,
			wantToken:   "vault-github-token",
			wantSources: []Source{SourceEnvironment, SourceVault},
		},
		{
			name:        "gh before GCM",
			env:         map[string]string{},
			vault:       emptyVault(),
			wantSource:  SourceGitHubCLI,
			wantToken:   "gh-cli-token",
			wantSources: []Source{SourceEnvironment, SourceVault, SourceGitHubCLI},
			wantCalls:   []string{"gh"},
		},
		{
			name:        "anonymous after all providers miss",
			env:         map[string]string{},
			vault:       emptyVault(),
			wantSource:  SourceAnonymous,
			wantToken:   "",
			wantSources: []Source{SourceEnvironment, SourceVault, SourceGitHubCLI, SourceGCM, SourceAnonymous},
			wantCalls:   []string{"gh", "git"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runner := runnerWithTokens()
			if tc.name == "anonymous after all providers miss" {
				runner.handler = nil
			}
			resolution := resolveForTest(t, testChain(tc.env, tc.vault, runner), forge.HostGitHub)
			if resolution.Credential.Source != tc.wantSource || resolution.Credential.Token != tc.wantToken {
				t.Fatalf("credential = %#v, want source %s token %q", resolution.Credential, tc.wantSource, tc.wantToken)
			}
			if got := attemptSources(resolution); !reflect.DeepEqual(got, tc.wantSources) {
				t.Fatalf("attempt sources = %v, want %v", got, tc.wantSources)
			}
			var calls []string
			for _, call := range runner.calls {
				calls = append(calls, call.name)
			}
			if !reflect.DeepEqual(calls, tc.wantCalls) {
				t.Fatalf("command calls = %v, want %v", calls, tc.wantCalls)
			}
		})
	}

	t.Run("GCM before anonymous", func(t *testing.T) {
		runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
			if req.Name == "gh" {
				return CommandResult{ExitCode: 1, Stderr: []byte("not signed in\n")}, nil
			}
			return CommandResult{Stdout: []byte("username=hubot\npassword=gcm-token\n")}, nil
		}}
		resolution := resolveForTest(t, testChain(map[string]string{}, emptyVault(), runner), forge.HostGitHub)
		if resolution.Credential.Source != SourceGCM || resolution.Credential.Token != "gcm-token" {
			t.Fatalf("credential = %#v", resolution.Credential)
		}
		want := []Source{SourceEnvironment, SourceVault, SourceGitHubCLI, SourceGCM}
		if got := attemptSources(resolution); !reflect.DeepEqual(got, want) {
			t.Fatalf("attempt sources = %v, want %v", got, want)
		}
	})
}

func TestResolveChainOrderBitbucket(t *testing.T) {
	linkedRepo := forge.RepoRef{Host: forge.HostBitbucket, Owner: "acme", Repo: "api"}
	t.Run("user API token pair before access token", func(t *testing.T) {
		runner := &fakeRunner{}
		resolution := resolveRepoForTest(t, testChain(map[string]string{
			"BITBUCKET_EMAIL":        "dev@example.test",
			"BITBUCKET_API_TOKEN":    "bb-user-token",
			"BITBUCKET_ACCESS_TOKEN": "bb-access-token",
		}, emptyVault(), runner), forge.HostBitbucket, linkedRepo)
		if resolution.Credential.Kind != KindBitbucketUserToken || resolution.Credential.Token != "bb-user-token" {
			t.Fatalf("credential = %#v", resolution.Credential)
		}
		if len(runner.calls) != 0 {
			t.Fatalf("unexpected helper calls before env resolution: %#v", runner.calls)
		}
	})

	t.Run("access token env", func(t *testing.T) {
		runner := &fakeRunner{}
		resolution := resolveRepoForTest(t, testChain(map[string]string{
			"BITBUCKET_ACCESS_TOKEN": "bb-access-token",
		}, emptyVault(), runner), forge.HostBitbucket, linkedRepo)
		if resolution.Credential.Kind != KindBitbucketAccessToken || resolution.Credential.Source != SourceEnvironment {
			t.Fatalf("credential = %#v", resolution.Credential)
		}
		if len(runner.calls) != 0 {
			t.Fatalf("unexpected helper calls before env resolution: %#v", runner.calls)
		}
	})

	t.Run("vault before GCM helper", func(t *testing.T) {
		runner := &fakeRunner{}
		vault := &memoryVault{credentials: map[forge.Host]Credential{
			forge.HostBitbucket: {Kind: KindBitbucketAccessToken, Token: "vault-bitbucket-token"},
		}}
		resolution := resolveRepoForTest(t, testChain(map[string]string{}, vault, runner), forge.HostBitbucket, linkedRepo)
		if resolution.Credential.Source != SourceVault || resolution.Credential.Token != "vault-bitbucket-token" {
			t.Fatalf("credential = %#v", resolution.Credential)
		}
		if len(runner.calls) != 0 {
			t.Fatalf("unexpected helper calls before vault resolution: %#v", runner.calls)
		}
	})

	t.Run("bitbucket GCM is explicit fallback without a linked repo", func(t *testing.T) {
		runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
			return CommandResult{Stdout: []byte("username=bb\npassword=must-not-be-read\n")}, nil
		}}
		resolution := resolveForTest(t, testChain(map[string]string{}, emptyVault(), runner), forge.HostBitbucket)
		if resolution.Credential.Kind != KindAnonymous {
			t.Fatalf("credential = %#v, want anonymous", resolution.Credential)
		}
		if len(runner.calls) != 0 {
			t.Fatalf("bitbucket GCM must not be invoked without a linked repository: %#v", runner.calls)
		}
		wantSources := []Source{SourceEnvironment, SourceVault, SourceGitHubCLI, SourceGCM, SourceAnonymous}
		if got := attemptSources(resolution); !reflect.DeepEqual(got, wantSources) {
			t.Fatalf("attempt sources = %v, want %v", got, wantSources)
		}
		gcmAttempt := resolution.Attempts[3]
		if gcmAttempt.Outcome != OutcomeSkipped || !strings.Contains(gcmAttempt.Detail, "requires a linked repository") {
			t.Fatalf("GCM fallback attempt = %#v", gcmAttempt)
		}
	})
}

func TestResolveBitbucketGCMValidatedBearerWireFormats(t *testing.T) {
	runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
		return CommandResult{Stdout: []byte("username=bitbucket-user\npassword=bitbucket-gcm-token\n")}, nil
	}}
	chain := testChain(map[string]string{}, emptyVault(), runner)
	repo := forge.RepoRef{Host: forge.HostBitbucket, Owner: "acme", Repo: "api"}
	type validation struct {
		credential  Credential
		repo        forge.RepoRef
		hasDeadline bool
	}
	var validations []validation
	chain.CredentialValidator = func(ctx context.Context, credential Credential, gotRepo forge.RepoRef) error {
		_, hasDeadline := ctx.Deadline()
		validations = append(validations, validation{credential: credential, repo: gotRepo, hasDeadline: hasDeadline})
		return nil
	}

	resolution := resolveRepoForTest(t, chain, forge.HostBitbucket, repo)
	if resolution.Credential.Source != SourceGCM || resolution.Credential.Kind != KindBitbucketAccessToken || resolution.Credential.Token != "bitbucket-gcm-token" {
		t.Fatalf("credential = %#v, want validated GCM Bearer/access-token credential", resolution.Credential)
	}
	if len(validations) != 1 {
		t.Fatalf("validation calls = %d, want one Bearer validation", len(validations))
	}
	if validations[0].credential.Kind != KindBitbucketAccessToken || validations[0].repo != repo || !validations[0].hasDeadline {
		t.Fatalf("validation = %#v, want bounded Bearer validation against linked repo", validations[0])
	}
	if len(runner.calls) != 1 || runner.calls[0].name != "git" {
		t.Fatalf("helper calls = %#v, want only git credential fill", runner.calls)
	}
	gcm := runner.calls[0]
	if gcm.stdin != "protocol=https\nhost=bitbucket.org\n\n" {
		t.Fatalf("git credential stdin = %q", gcm.stdin)
	}
	if !gcm.hasDeadline || !containsEnv(gcm.env, "GIT_TERMINAL_PROMPT=0") || !containsEnv(gcm.env, "GCM_INTERACTIVE=never") {
		t.Fatalf("git credential invocation is not bounded/noninteractive: %#v", gcm)
	}
	for _, assignment := range gcm.env {
		if strings.HasPrefix(assignment, "GIT_CONFIG") {
			t.Fatalf("git config must remain the user's normal config, got env override %q", assignment)
		}
	}

	rest := resolution.Credential.ForgeCredential()
	if rest.Kind != forge.CredentialBearer || rest.Token != "bitbucket-gcm-token" || rest.Username != "" {
		t.Fatalf("REST credential = %#v, want Bearer token without username", rest)
	}
	pair := "x-token-auth:bitbucket-gcm-token"
	wantGit := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(pair))
	if got := resolution.Credential.GitAuthHeader(); got != wantGit {
		t.Fatalf("GitAuthHeader() = %q, want %q", got, wantGit)
	}
}

func TestResolveBitbucketGCMFallsBackToDocumentedBasicWhenEmailExists(t *testing.T) {
	runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
		return CommandResult{Stdout: []byte("username=dev@example.test\npassword=bitbucket-user-api-token\n")}, nil
	}}
	chain := testChain(map[string]string{}, emptyVault(), runner)
	repo := forge.RepoRef{Host: forge.HostBitbucket, Owner: "acme", Repo: "api"}
	var kinds []Kind
	chain.CredentialValidator = func(ctx context.Context, credential Credential, gotRepo forge.RepoRef) error {
		kinds = append(kinds, credential.Kind)
		if credential.Kind == KindBitbucketAccessToken {
			return errors.New("bearer validation failed")
		}
		if gotRepo != repo {
			return errors.New("wrong repository")
		}
		return nil
	}

	resolution := resolveRepoForTest(t, chain, forge.HostBitbucket, repo)
	if resolution.Credential.Source != SourceGCM || resolution.Credential.Kind != KindBitbucketUserToken || resolution.Credential.Email != "dev@example.test" {
		t.Fatalf("credential = %#v, want validated GCM Basic user API token", resolution.Credential)
	}
	if !reflect.DeepEqual(kinds, []Kind{KindBitbucketUserToken}) {
		t.Fatalf("validation kinds = %v, want Basic tried first and selected without Bearer", kinds)
	}
	rest := resolution.Credential.ForgeCredential()
	if rest.Kind != forge.CredentialBasic || rest.Username != "dev@example.test" || rest.Token != "bitbucket-user-api-token" {
		t.Fatalf("REST credential = %#v, want Basic email/token", rest)
	}
	pair := "x-bitbucket-api-token-auth:bitbucket-user-api-token"
	wantGit := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(pair))
	if got := resolution.Credential.GitAuthHeader(); got != wantGit {
		t.Fatalf("GitAuthHeader() = %q, want %q", got, wantGit)
	}
}

// TestResolveBitbucketGCMBasicWinsWhenBearerAlsoValidates pins the Atlassian
// ambiguity: user API tokens also pass Bearer validation, but the spec wires
// them as Basic email:token / x-bitbucket-api-token-auth with identity, so the
// Basic candidate must be validated first.
func TestResolveBitbucketGCMBasicWinsWhenBearerAlsoValidates(t *testing.T) {
	runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
		return CommandResult{Stdout: []byte("username=dev@example.test\npassword=bitbucket-user-api-token\n")}, nil
	}}
	chain := testChain(map[string]string{}, emptyVault(), runner)
	repo := forge.RepoRef{Host: forge.HostBitbucket, Owner: "acme", Repo: "api"}
	var kinds []Kind
	chain.CredentialValidator = func(ctx context.Context, credential Credential, gotRepo forge.RepoRef) error {
		kinds = append(kinds, credential.Kind)
		return nil // every shape validates, as Atlassian documents for user API tokens
	}
	resolution := resolveRepoForTest(t, chain, forge.HostBitbucket, repo)
	if resolution.Credential.Kind != KindBitbucketUserToken {
		t.Fatalf("credential kind = %v, want Basic user API token even though Bearer also validates", resolution.Credential.Kind)
	}
	if !reflect.DeepEqual(kinds, []Kind{KindBitbucketUserToken}) {
		t.Fatalf("validation kinds = %v, want Basic tried first and selected", kinds)
	}
}

func TestResolveBitbucketGCMInvalidOrInsufficientFallsBackWithRedaction(t *testing.T) {
	repo := forge.RepoRef{Host: forge.HostBitbucket, Owner: "acme", Repo: "api"}

	t.Run("bearer insufficient and username too ambiguous for Basic", func(t *testing.T) {
		token := "plain-bitbucket-gcm-token"
		username := "bitbucket-account-name"
		runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
			return CommandResult{Stdout: []byte("username=" + username + "\npassword=" + token + "\n")}, nil
		}}
		chain := testChain(map[string]string{}, emptyVault(), runner)
		chain.CredentialValidator = func(ctx context.Context, credential Credential, gotRepo forge.RepoRef) error {
			return errors.New("validation failed for " + token + " belonging to " + username)
		}
		resolution := resolveRepoForTest(t, chain, forge.HostBitbucket, repo)
		if resolution.Credential.Kind != KindAnonymous {
			t.Fatalf("credential = %#v, want anonymous fallback", resolution.Credential)
		}
		if len(runner.calls) != 1 {
			t.Fatalf("helper calls = %#v, want one git credential fill", runner.calls)
		}
		gcmAttempt := resolution.Attempts[3]
		if gcmAttempt.Outcome != OutcomeError || !strings.Contains(gcmAttempt.Detail, "failed linked repository/pull-request validation") {
			t.Fatalf("GCM attempt = %#v", gcmAttempt)
		}
		if strings.Contains(gcmAttempt.Detail, token) || strings.Contains(gcmAttempt.Detail, username) {
			t.Fatalf("unredacted GCM material in detail %q", gcmAttempt.Detail)
		}
		if !strings.Contains(gcmAttempt.Detail, "***") {
			t.Fatalf("expected redaction mask in detail %q", gcmAttempt.Detail)
		}
	})

	t.Run("unsupported helper shape is not validated", func(t *testing.T) {
		runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
			return CommandResult{Stdout: []byte("username=not-an-email\npassword=whitespace token\n")}, nil
		}}
		chain := testChain(map[string]string{}, emptyVault(), runner)
		called := false
		chain.CredentialValidator = func(ctx context.Context, credential Credential, gotRepo forge.RepoRef) error {
			called = true
			return nil
		}
		resolution := resolveRepoForTest(t, chain, forge.HostBitbucket, repo)
		if resolution.Credential.Kind != KindAnonymous {
			t.Fatalf("credential = %#v, want anonymous fallback", resolution.Credential)
		}
		if called {
			t.Fatal("unsupported helper shape reached repo validation")
		}
		gcmAttempt := resolution.Attempts[3]
		if gcmAttempt.Outcome != OutcomeError || !strings.Contains(gcmAttempt.Detail, "supported Bitbucket credential") {
			t.Fatalf("GCM attempt = %#v", gcmAttempt)
		}
	})
}

func TestResolveForRepositoryRejectsHostMismatchBeforeHelpers(t *testing.T) {
	runner := &fakeRunner{}
	chain := testChain(map[string]string{}, emptyVault(), runner)
	_, err := chain.ResolveForRepository(context.Background(), forge.HostBitbucket, forge.RepoRef{Host: forge.HostGitHub, Owner: "acme", Repo: "api"})
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("ResolveForRepository() = %v, want host mismatch", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("helper calls after host mismatch: %#v", runner.calls)
	}
}

func TestVaultProviderSkippedWhenPlatformUnavailable(t *testing.T) {
	vault := emptyVault()
	chain := testChain(map[string]string{}, vault, &fakeRunner{})
	chain.VaultAvailable = false
	resolution := resolveForTest(t, chain, forge.HostGitHub)
	if vault.loads != 0 {
		t.Fatalf("vault was read despite being platform-unavailable")
	}
	var vaultAttempt *Attempt
	for i := range resolution.Attempts {
		if resolution.Attempts[i].Source == SourceVault {
			vaultAttempt = &resolution.Attempts[i]
		}
	}
	if vaultAttempt == nil || vaultAttempt.Outcome != OutcomeSkipped {
		t.Fatalf("vault attempt = %#v", vaultAttempt)
	}
}

func TestHelperInvocationsAreNoninteractiveBoundedAndPreserveGitConfig(t *testing.T) {
	runner := &fakeRunner{}
	chain := testChain(map[string]string{}, emptyVault(), runner)
	chain.VaultAvailable = false
	resolveForTest(t, chain, forge.HostGitHub)
	if len(runner.calls) != 2 {
		t.Fatalf("command calls = %#v, want gh and git", runner.calls)
	}

	gh := runner.calls[0]
	if gh.name != "gh" || !reflect.DeepEqual(gh.args, []string{"auth", "token", "--hostname", "github.com"}) {
		t.Fatalf("gh invocation = %#v", gh)
	}
	if !gh.hasDeadline {
		t.Fatal("gh invocation has no timeout deadline")
	}
	if !containsEnv(gh.env, "GH_PROMPT_DISABLED=1") {
		t.Fatalf("gh env missing GH_PROMPT_DISABLED: %v", gh.env)
	}

	gcm := runner.calls[1]
	if gcm.name != "git" || !reflect.DeepEqual(gcm.args, []string{"credential", "fill"}) {
		t.Fatalf("git invocation = %#v", gcm)
	}
	if gcm.stdin != "protocol=https\nhost=github.com\n\n" {
		t.Fatalf("git credential stdin = %q", gcm.stdin)
	}
	if !gcm.hasDeadline {
		t.Fatal("git credential invocation has no timeout deadline")
	}
	for _, assignment := range gcm.env {
		if strings.HasPrefix(assignment, "GIT_CONFIG") {
			t.Fatalf("git config must remain the user's normal config, got env override %q", assignment)
		}
	}
	if !containsEnv(gcm.env, "GIT_TERMINAL_PROMPT=0") || !containsEnv(gcm.env, "GCM_INTERACTIVE=never") {
		t.Fatalf("git env missing noninteractive keys: %v", gcm.env)
	}
	for _, call := range runner.calls {
		for _, arg := range call.args {
			if strings.Contains(arg, "token") && arg != "token" {
				t.Fatalf("possible secret material in argv: %v", call.args)
			}
		}
	}
}

func containsEnv(env []string, want string) bool {
	for _, value := range env {
		if value == want {
			return true
		}
	}
	return false
}

func TestHelperFailureDetailsAreRedacted(t *testing.T) {
	ghToken := "plain-gh-token-for-redaction"
	gcmToken := "plain-gcm-token-for-redaction"
	runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
		if req.Name == "gh" {
			return CommandResult{
				ExitCode: 4,
				Stdout:   []byte(ghToken + "\n"),
				Stderr:   []byte("fatal: authentication failed for " + ghToken + "\n"),
			}, nil
		}
		return CommandResult{
			ExitCode: 4,
			Stdout:   []byte("username=hubot\npassword=" + gcmToken + "\n"),
			Stderr:   []byte("fatal: helper rejected " + gcmToken + "\n"),
		}, nil
	}}
	resolution := resolveForTest(t, testChain(map[string]string{}, emptyVault(), runner), forge.HostGitHub)
	if resolution.Credential.Kind != KindAnonymous {
		t.Fatalf("credential = %#v, want anonymous fallback", resolution.Credential)
	}
	for _, attempt := range resolution.Attempts {
		if strings.Contains(attempt.Detail, ghToken) || strings.Contains(attempt.Detail, gcmToken) {
			t.Fatalf("unredacted token in attempt detail %q", attempt.Detail)
		}
		if strings.Contains(attempt.Detail, "authentication failed") || strings.Contains(attempt.Detail, "helper rejected") {
			t.Fatalf("helper stderr prose must not be copied into detail %q", attempt.Detail)
		}
	}
}

// TestHelperFailureStderrOpaqueTokenInProse pins the strict stderr contract:
// when a failing helper writes no stdout at all, an opaque credential embedded
// in a stderr sentence has no exact-value source to redact against, so the
// only safe behavior is to never copy stderr prose into diagnostics.
func TestHelperFailureStderrOpaqueTokenInProse(t *testing.T) {
	opaque := "opaque-helper-token-123456789"
	runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
		return CommandResult{
			ExitCode: 4,
			Stderr:   []byte("fatal: authentication failed for " + opaque + "\n"),
		}, nil
	}}
	resolution := resolveForTest(t, testChain(map[string]string{}, emptyVault(), runner), forge.HostGitHub)
	if resolution.Credential.Kind != KindAnonymous {
		t.Fatalf("credential = %#v, want anonymous fallback", resolution.Credential)
	}
	for _, attempt := range resolution.Attempts {
		if strings.Contains(attempt.Detail, opaque) {
			t.Fatalf("opaque stderr token leaked into detail %q", attempt.Detail)
		}
	}
}

func TestIncompleteBitbucketEnvironmentDoesNotEchoToken(t *testing.T) {
	partial := "partial-bitbucket-token"
	resolution := resolveForTest(t, testChain(map[string]string{
		"BITBUCKET_API_TOKEN": partial,
	}, emptyVault(), &fakeRunner{}), forge.HostBitbucket)
	for _, attempt := range resolution.Attempts {
		if strings.Contains(attempt.Detail, partial) {
			t.Fatalf("partial env token leaked in detail %q", attempt.Detail)
		}
	}
}

func TestMergeEnvironmentPreservesNormalGitEnvironment(t *testing.T) {
	merged := mergeEnvironment(
		[]string{"PATH=original", "GIT_CONFIG_GLOBAL=C:/users/example/.gitconfig", "GIT_TERMINAL_PROMPT=1"},
		[]string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never"},
	)
	if !containsEnv(merged, "GIT_CONFIG_GLOBAL=C:/users/example/.gitconfig") {
		t.Fatalf("normal git config environment was not preserved: %v", merged)
	}
	if !containsEnv(merged, "GIT_TERMINAL_PROMPT=0") || containsEnv(merged, "GIT_TERMINAL_PROMPT=1") {
		t.Fatalf("noninteractive override not applied exactly once: %v", merged)
	}
	if !containsEnv(merged, "GCM_INTERACTIVE=never") || !containsEnv(merged, "PATH=original") {
		t.Fatalf("merged environment missing values: %v", merged)
	}
}

func TestRunnerErrorWrappingIsRedacted(t *testing.T) {
	token := "plain-error-token-for-redaction"
	runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
		return CommandResult{Stdout: []byte(token + "\n")}, errors.New("spawn failed")
	}}
	resolution := resolveForTest(t, testChain(map[string]string{}, emptyVault(), runner), forge.HostGitHub)
	for _, attempt := range resolution.Attempts {
		if strings.Contains(attempt.Detail, token) {
			t.Fatalf("token leaked through runner error path: %q", attempt.Detail)
		}
	}
}
