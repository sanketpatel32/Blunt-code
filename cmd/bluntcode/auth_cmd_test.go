package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"bluntcode/internal/auth"
	"bluntcode/internal/forge"
)

type cliMemoryVault struct {
	credentials map[forge.Host]auth.Credential
}

func newCLIMemoryVault() *cliMemoryVault {
	return &cliMemoryVault{credentials: map[forge.Host]auth.Credential{}}
}

func (v *cliMemoryVault) Load(host forge.Host) (auth.Credential, error) {
	credential, ok := v.credentials[host]
	if !ok {
		return auth.Credential{}, auth.ErrNoStoredCredential
	}
	return credential, nil
}

func (v *cliMemoryVault) Save(host forge.Host, credential auth.Credential) error {
	v.credentials[host] = credential
	return nil
}

func (v *cliMemoryVault) Delete(host forge.Host) error {
	delete(v.credentials, host)
	return nil
}

func runAuthForTest(args []string, stdin string, deps authDeps) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := runAuthWithDeps(args, strings.NewReader(stdin), &stdout, &stderr, deps)
	return code, stdout.String(), stderr.String()
}

func TestAuthHelp(t *testing.T) {
	code, stdout, stderr := runAuthForTest(nil, "", authDeps{})
	if code != 0 {
		t.Fatalf("auth help exit = %d", code)
	}
	if !strings.Contains(stdout, "Blunt Code forge authentication") || !strings.Contains(stdout, "Tokens are read from stdin") {
		t.Fatalf("unexpected help output:\n%s", stdout)
	}
	if stderr != "" {
		t.Fatalf("help stderr = %q", stderr)
	}
}

func TestAuthLoginStoresGitHubTokenWithoutEchoingIt(t *testing.T) {
	vault := newCLIMemoryVault()
	token := "cli-github-token-secret"
	code, stdout, stderr := runAuthForTest([]string{"login", "github"}, token+"\n", authDeps{vault: vault})
	if code != 0 {
		t.Fatalf("login exit = %d stderr %q", code, stderr)
	}
	credential := vault.credentials[forge.HostGitHub]
	if credential.Kind != auth.KindGitHubToken || credential.Token != token || credential.Source != auth.SourceVault {
		t.Fatalf("stored credential = %#v", credential)
	}
	if strings.Contains(stdout+stderr, token) {
		t.Fatalf("token echoed in output stdout=%q stderr=%q", stdout, stderr)
	}
}

func TestAuthLoginBitbucketKinds(t *testing.T) {
	t.Run("user API token with email", func(t *testing.T) {
		vault := newCLIMemoryVault()
		code, _, stderr := runAuthForTest([]string{"login", "bitbucket", "--email", "dev@example.test"}, "bb-user-token\n", authDeps{vault: vault})
		if code != 0 {
			t.Fatalf("login exit = %d stderr %q", code, stderr)
		}
		credential := vault.credentials[forge.HostBitbucket]
		if credential.Kind != auth.KindBitbucketUserToken || credential.Email != "dev@example.test" {
			t.Fatalf("stored credential = %#v", credential)
		}
	})
	t.Run("access token without email", func(t *testing.T) {
		vault := newCLIMemoryVault()
		code, _, stderr := runAuthForTest([]string{"login", "bitbucket"}, "bb-access-token\n", authDeps{vault: vault})
		if code != 0 {
			t.Fatalf("login exit = %d stderr %q", code, stderr)
		}
		if got := vault.credentials[forge.HostBitbucket].Kind; got != auth.KindBitbucketAccessToken {
			t.Fatalf("kind = %s", got)
		}
	})
}

func TestAuthLoginRejectsBadInputWithoutStoring(t *testing.T) {
	vault := newCLIMemoryVault()
	code, _, stderr := runAuthForTest([]string{"login", "github", "--email", "dev@example.test"}, "token\n", authDeps{vault: vault})
	if code != 2 || !strings.Contains(stderr, "--email is only valid") {
		t.Fatalf("github --email exit/output = %d %q", code, stderr)
	}
	code, _, stderr = runAuthForTest([]string{"login", "bitbucket"}, "\n", authDeps{vault: vault})
	if code != 2 || !strings.Contains(stderr, "token is required") {
		t.Fatalf("empty token exit/output = %d %q", code, stderr)
	}
	if len(vault.credentials) != 0 {
		t.Fatalf("invalid input stored credentials: %#v", vault.credentials)
	}
}

func TestAuthLogoutRemovesOnlyVaultEntry(t *testing.T) {
	vault := newCLIMemoryVault()
	vault.credentials[forge.HostGitHub] = auth.Credential{Host: forge.HostGitHub, Kind: auth.KindGitHubToken, Token: "logout-token"}
	code, stdout, stderr := runAuthForTest([]string{"logout", "github"}, "", authDeps{vault: vault})
	if code != 0 {
		t.Fatalf("logout exit = %d stderr %q", code, stderr)
	}
	if _, ok := vault.credentials[forge.HostGitHub]; ok {
		t.Fatal("vault credential survived logout")
	}
	if strings.Contains(stdout+stderr, "logout-token") {
		t.Fatalf("token echoed by logout: %q %q", stdout, stderr)
	}
	if !strings.Contains(stdout, "git config were not changed") {
		t.Fatalf("logout should state external auth state is unchanged: %q", stdout)
	}
}

func TestAuthStatusShowsSourceAndKindNeverToken(t *testing.T) {
	vault := newCLIMemoryVault()
	vault.credentials[forge.HostGitHub] = auth.Credential{Host: forge.HostGitHub, Kind: auth.KindGitHubToken, Token: "status-vault-token"}
	runner := func(ctx context.Context, req auth.CommandRequest) (auth.CommandResult, error) {
		return auth.CommandResult{ExitCode: 1}, nil
	}
	chain := &auth.Chain{
		LookupEnv:      func(string) string { return "" },
		Vault:          vault,
		VaultAvailable: true,
		Runner:         runner,
	}
	code, stdout, stderr := runAuthForTest([]string{"status"}, "", authDeps{vault: vault, chain: chain})
	if code != 0 {
		t.Fatalf("status exit = %d stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "github.com") || !strings.Contains(stdout, "vault") || !strings.Contains(stdout, "GitHub token") {
		t.Fatalf("status output missing source/kind:\n%s", stdout)
	}
	if strings.Contains(stdout+stderr, "status-vault-token") {
		t.Fatalf("token echoed by status: %q %q", stdout, stderr)
	}
	if !strings.Contains(stdout, "Repository access is validated separately") {
		t.Fatalf("status output missing validation/identity distinction:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Bitbucket GCM is not claimed here") {
		t.Fatalf("status output missing honest no-repo GCM caveat:\n%s", stdout)
	}
}

func TestAuthStatusBitbucketDoesNotProbeGCMWithoutRepo(t *testing.T) {
	calls := 0
	runner := func(ctx context.Context, req auth.CommandRequest) (auth.CommandResult, error) {
		calls++
		return auth.CommandResult{ExitCode: 1}, nil
	}
	chain := &auth.Chain{
		LookupEnv:      func(string) string { return "" },
		Vault:          newCLIMemoryVault(),
		VaultAvailable: true,
		Runner:         runner,
	}
	code, stdout, stderr := runAuthForTest([]string{"status", "bitbucket"}, "", authDeps{vault: newCLIMemoryVault(), chain: chain})
	if code != 0 {
		t.Fatalf("status exit = %d stderr %q", code, stderr)
	}
	if calls != 0 {
		t.Fatalf("status probed helpers without a linked repository: %d calls", calls)
	}
	if !strings.Contains(stdout, "anonymous") || !strings.Contains(stdout, "not claimed here") {
		t.Fatalf("status output is not explicit about unvalidated GCM fallback:\n%s", stdout)
	}
}

func TestAuthStatusScrubsHelperFailuresAcrossAllOutput(t *testing.T) {
	ghToken := "status-gh-failure-token"
	gcmToken := "status-gcm-failure-token"
	runner := func(ctx context.Context, req auth.CommandRequest) (auth.CommandResult, error) {
		if req.Name == "gh" {
			return auth.CommandResult{ExitCode: 4, Stdout: []byte(ghToken + "\n"), Stderr: []byte("bad " + ghToken)}, nil
		}
		return auth.CommandResult{ExitCode: 4, Stdout: []byte("password=" + gcmToken + "\n"), Stderr: []byte("bad " + gcmToken)}, nil
	}
	chain := &auth.Chain{
		LookupEnv:      func(string) string { return "" },
		Vault:          newCLIMemoryVault(),
		VaultAvailable: true,
		Runner:         runner,
	}
	code, stdout, stderr := runAuthForTest([]string{"status", "github"}, "", authDeps{vault: newCLIMemoryVault(), chain: chain})
	if code != 0 {
		t.Fatalf("status exit = %d stderr %q", code, stderr)
	}
	combined := stdout + stderr
	if strings.Contains(combined, ghToken) || strings.Contains(combined, gcmToken) {
		t.Fatalf("unredacted helper token in output: %q", combined)
	}
	if strings.Contains(combined, "bad ") {
		t.Fatalf("helper stderr prose must not be copied into output: %q", combined)
	}
}
