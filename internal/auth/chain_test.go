package auth

import (
	"context"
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
	t.Run("user API token pair before access token", func(t *testing.T) {
		runner := &fakeRunner{}
		resolution := resolveForTest(t, testChain(map[string]string{
			"BITBUCKET_EMAIL":        "dev@example.test",
			"BITBUCKET_API_TOKEN":    "bb-user-token",
			"BITBUCKET_ACCESS_TOKEN": "bb-access-token",
		}, emptyVault(), runner), forge.HostBitbucket)
		if resolution.Credential.Kind != KindBitbucketUserToken || resolution.Credential.Token != "bb-user-token" {
			t.Fatalf("credential = %#v", resolution.Credential)
		}
		if len(runner.calls) != 0 {
			t.Fatalf("unexpected helper calls: %#v", runner.calls)
		}
	})

	t.Run("access token env", func(t *testing.T) {
		resolution := resolveForTest(t, testChain(map[string]string{
			"BITBUCKET_ACCESS_TOKEN": "bb-access-token",
		}, emptyVault(), &fakeRunner{}), forge.HostBitbucket)
		if resolution.Credential.Kind != KindBitbucketAccessToken || resolution.Credential.Source != SourceEnvironment {
			t.Fatalf("credential = %#v", resolution.Credential)
		}
	})

	t.Run("bitbucket GCM fallback stays out of default chain", func(t *testing.T) {
		runner := &fakeRunner{handler: func(req CommandRequest) (CommandResult, error) {
			return CommandResult{Stdout: []byte("username=bb\npassword=must-not-be-read\n")}, nil
		}}
		resolution := resolveForTest(t, testChain(map[string]string{}, emptyVault(), runner), forge.HostBitbucket)
		if resolution.Credential.Kind != KindAnonymous {
			t.Fatalf("credential = %#v, want anonymous", resolution.Credential)
		}
		if len(runner.calls) != 0 {
			t.Fatalf("bitbucket GCM must not be invoked while unverified: %#v", runner.calls)
		}
		wantSources := []Source{SourceEnvironment, SourceVault, SourceGitHubCLI, SourceGCM, SourceAnonymous}
		if got := attemptSources(resolution); !reflect.DeepEqual(got, wantSources) {
			t.Fatalf("attempt sources = %v, want %v", got, wantSources)
		}
		gcmAttempt := resolution.Attempts[3]
		if gcmAttempt.Outcome != OutcomeSkipped || !strings.Contains(gcmAttempt.Detail, "REST capability is unconfirmed") {
			t.Fatalf("GCM fallback attempt = %#v", gcmAttempt)
		}
	})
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
	var sawMask bool
	for _, attempt := range resolution.Attempts {
		if strings.Contains(attempt.Detail, ghToken) || strings.Contains(attempt.Detail, gcmToken) {
			t.Fatalf("unredacted token in attempt detail %q", attempt.Detail)
		}
		if strings.Contains(attempt.Detail, "***") {
			sawMask = true
		}
	}
	if !sawMask {
		t.Fatalf("expected redaction mask in helper failure attempts: %#v", resolution.Attempts)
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
