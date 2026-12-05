package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"bluntcode/internal/forge"
	"bluntcode/internal/process"
	"bluntcode/internal/redact"
)

const (
	defaultGHTimeout  = 5 * time.Second
	defaultGCMTimeout = 8 * time.Second
	commandOutputCap  = 64 << 10
	maxDetailChars    = 320
)

// AttemptOutcome describes what happened at one chain step. Details are
// sanitized before they are stored here and are safe to print.
type AttemptOutcome string

const (
	OutcomeHit     AttemptOutcome = "hit"
	OutcomeMiss    AttemptOutcome = "miss"
	OutcomeSkipped AttemptOutcome = "skipped"
	OutcomeError   AttemptOutcome = "error"
)

type Attempt struct {
	Source  Source
	Outcome AttemptOutcome
	Detail  string
}

// Resolution is the selected credential plus the ordered chain evidence that
// led to it. Attempt details never intentionally include raw helper stdout;
// helper stderr is redacted and bounded.
type Resolution struct {
	Credential Credential
	Attempts   []Attempt
}

// CommandRequest is the bounded non-interactive helper invocation used by
// chain providers. Env contains only non-interactive overrides; the default
// runner merges them into the inherited environment rather than replacing it.
type CommandRequest struct {
	Name  string
	Args  []string
	Stdin []byte
	Env   []string
}

type CommandResult struct {
	Stdout    []byte
	Stderr    []byte
	ExitCode  int
	Truncated bool
}

type CommandRunner func(context.Context, CommandRequest) (CommandResult, error)

// Chain resolves one credential for one host. Every dependency is injectable
// so acceptance tests use fakes and never read real credentials, invoke real
// helpers, or inspect vault contents.
type Chain struct {
	LookupEnv      func(string) string
	Vault          Vault
	VaultAvailable bool
	Runner         CommandRunner
	GHTimeout      time.Duration
	GCMTimeout     time.Duration
}

func NewChain(vault Vault) *Chain {
	return &Chain{
		LookupEnv:      os.Getenv,
		Vault:          vault,
		VaultAvailable: runtime.GOOS == "windows",
		Runner:         processCommand,
		GHTimeout:      defaultGHTimeout,
		GCMTimeout:     defaultGCMTimeout,
	}
}

func (c *Chain) lookupEnv() func(string) string {
	if c != nil && c.LookupEnv != nil {
		return c.LookupEnv
	}
	return os.Getenv
}

func (c *Chain) runner() CommandRunner {
	if c != nil && c.Runner != nil {
		return c.Runner
	}
	return processCommand
}

func (c *Chain) ghTimeout() time.Duration {
	if c != nil && c.GHTimeout > 0 {
		return c.GHTimeout
	}
	return defaultGHTimeout
}

func (c *Chain) gcmTimeout() time.Duration {
	if c != nil && c.GCMTimeout > 0 {
		return c.GCMTimeout
	}
	return defaultGCMTimeout
}

// Resolve walks the exact provider order for the host and stops at the first
// usable credential. Helper failures are soft: they are recorded in redacted
// form and resolution continues down the chain.
func (c *Chain) Resolve(ctx context.Context, host forge.Host) (Resolution, error) {
	if host != forge.HostGitHub && host != forge.HostBitbucket {
		return Resolution{}, fmt.Errorf("unsupported forge host %q", host)
	}
	resolution := Resolution{}
	add := func(source Source, outcome AttemptOutcome, detail string) {
		resolution.Attempts = append(resolution.Attempts, Attempt{Source: source, Outcome: outcome, Detail: detail})
	}
	hit := func(credential Credential) (Resolution, error) {
		resolution.Credential = credential
		add(credential.Source, OutcomeHit, "")
		return resolution, nil
	}

	credential, detail, ok := c.resolveEnvironment(host)
	if ok {
		return hit(credential)
	}
	if detail != "" {
		add(SourceEnvironment, OutcomeError, detail)
	} else {
		add(SourceEnvironment, OutcomeMiss, "")
	}

	if !c.vaultAvailable() {
		add(SourceVault, OutcomeSkipped, "encrypted vault is not available on this platform")
	} else {
		credential, detail, ok = c.resolveVault(host)
		if ok {
			return hit(credential)
		}
		if detail != "" {
			add(SourceVault, OutcomeError, detail)
		} else {
			add(SourceVault, OutcomeMiss, "")
		}
	}

	if host != forge.HostGitHub {
		add(SourceGitHubCLI, OutcomeSkipped, "gh is only a GitHub credential source")
	} else {
		credential, detail, ok = c.resolveGitHubCLI(ctx)
		if ok {
			return hit(credential)
		}
		if detail != "" {
			add(SourceGitHubCLI, OutcomeError, detail)
		} else {
			add(SourceGitHubCLI, OutcomeMiss, "")
		}
	}

	if host == forge.HostBitbucket {
		// The roadmap requires proof that a GCM-returned Bitbucket credential
		// works on the REST API before this row joins the default chain. GCM may
		// return either an OAuth access token (Bearer REST auth) or a Bitbucket
		// user API token (Basic email/token REST auth), and the credential-fill
		// output does not identify which one it returned. Until a live check
		// proves the exact shape and scopes, the safe fallback is to skip it.
		add(SourceGCM, OutcomeSkipped, "Bitbucket GCM is disabled because REST capability is unconfirmed")
	} else {
		credential, detail, ok = c.resolveGCM(ctx, host)
		if ok {
			return hit(credential)
		}
		if detail != "" {
			add(SourceGCM, OutcomeError, detail)
		} else {
			add(SourceGCM, OutcomeMiss, "")
		}
	}

	return hit(Anonymous(host))
}

func (c *Chain) vaultAvailable() bool {
	return c != nil && c.Vault != nil && c.VaultAvailable
}

func (c *Chain) resolveEnvironment(host forge.Host) (Credential, string, bool) {
	lookup := c.lookupEnv()
	value := func(name string) string {
		return strings.TrimSpace(lookup(name))
	}
	invalid := func(name string) string {
		return name + " is set but is not a usable credential"
	}

	switch host {
	case forge.HostGitHub:
		for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
			token := value(name)
			if token == "" {
				continue
			}
			credential := Credential{Host: host, Kind: KindGitHubToken, Token: token, Source: SourceEnvironment}
			if err := credential.Validate(); err != nil {
				return Credential{}, invalid(name), false
			}
			return credential, "", true
		}
	case forge.HostBitbucket:
		email, userToken := value("BITBUCKET_EMAIL"), value("BITBUCKET_API_TOKEN")
		if email != "" && userToken != "" {
			credential := Credential{Host: host, Kind: KindBitbucketUserToken, Email: email, Token: userToken, Source: SourceEnvironment}
			if err := credential.Validate(); err != nil {
				return Credential{}, "BITBUCKET_EMAIL or BITBUCKET_API_TOKEN is not a usable credential", false
			}
			return credential, "", true
		}
		if accessToken := value("BITBUCKET_ACCESS_TOKEN"); accessToken != "" {
			credential := Credential{Host: host, Kind: KindBitbucketAccessToken, Token: accessToken, Source: SourceEnvironment}
			if err := credential.Validate(); err != nil {
				return Credential{}, invalid("BITBUCKET_ACCESS_TOKEN"), false
			}
			return credential, "", true
		}
		if email != "" || userToken != "" {
			return Credential{}, "BITBUCKET_EMAIL and BITBUCKET_API_TOKEN must be set together", false
		}
	}
	return Credential{}, "", false
}

func (c *Chain) resolveVault(host forge.Host) (Credential, string, bool) {
	credential, err := c.Vault.Load(host)
	if err != nil {
		if errors.Is(err, ErrNoStoredCredential) {
			return Credential{}, "", false
		}
		return Credential{}, sanitizeDetail("read vault credential: " + err.Error()), false
	}
	credential.Host = host
	credential.Source = SourceVault
	if err := credential.Validate(); err != nil {
		return Credential{}, "stored vault credential is invalid", false
	}
	return credential, "", true
}

func (c *Chain) resolveGitHubCLI(ctx context.Context) (Credential, string, bool) {
	ctx, cancel := context.WithTimeout(ctx, c.ghTimeout())
	defer cancel()
	result, err := c.runner()(ctx, CommandRequest{
		Name: "gh",
		Args: []string{"auth", "token", "--hostname", string(forge.HostGitHub)},
		Env:  []string{"GH_PROMPT_DISABLED=1", "NO_COLOR=1"},
	})
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return Credential{}, "", false
		}
		return Credential{}, commandFailureDetail("gh auth token failed", result, err), false
	}
	if result.ExitCode != 0 || result.Truncated {
		return Credential{}, commandFailureDetail("gh auth token failed", result, nil), false
	}
	token := strings.TrimSpace(string(result.Stdout))
	credential := Credential{Host: forge.HostGitHub, Kind: KindGitHubToken, Token: token, Source: SourceGitHubCLI}
	if err := credential.Validate(); err != nil {
		return Credential{}, "gh auth token returned an unusable token", false
	}
	return credential, "", true
}

func (c *Chain) resolveGCM(ctx context.Context, host forge.Host) (Credential, string, bool) {
	ctx, cancel := context.WithTimeout(ctx, c.gcmTimeout())
	defer cancel()
	input := []byte("protocol=https\nhost=" + string(host) + "\n\n")
	result, err := c.runner()(ctx, CommandRequest{
		Name:  "git",
		Args:  []string{"credential", "fill"},
		Stdin: input,
		Env:   []string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never"},
	})
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return Credential{}, "", false
		}
		return Credential{}, commandFailureDetail("git credential fill failed", result, err), false
	}
	if result.ExitCode != 0 || result.Truncated {
		return Credential{}, commandFailureDetail("git credential fill failed", result, nil), false
	}
	_, password := parseCredentialFill(result.Stdout)
	if host != forge.HostGitHub {
		return Credential{}, "git credential fill did not produce a supported credential", false
	}
	credential := Credential{Host: host, Kind: KindGitHubToken, Token: password, Source: SourceGCM}
	if err := credential.Validate(); err != nil {
		return Credential{}, "git credential fill returned an unusable credential", false
	}
	return credential, "", true
}

func parseCredentialFill(stdout []byte) (username, password string) {
	for _, line := range strings.Split(string(stdout), "\n") {
		line = strings.TrimSuffix(line, "\r")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(key) {
		case "username":
			if username == "" {
				username = value
			}
		case "password":
			if password == "" {
				password = value
			}
		}
	}
	return username, password
}

func processCommand(ctx context.Context, req CommandRequest) (CommandResult, error) {
	var stdin *bytes.Reader
	if len(req.Stdin) > 0 {
		stdin = bytes.NewReader(req.Stdin)
	}
	processRequest := process.Request{
		Command:     req.Name,
		Args:        req.Args,
		Env:         mergeEnvironment(os.Environ(), req.Env),
		OutputLimit: commandOutputCap,
	}
	if stdin != nil {
		processRequest.Stdin = stdin
	}
	result, err := process.Run(ctx, processRequest)
	return CommandResult{
		Stdout:    result.Stdout,
		Stderr:    result.Stderr,
		ExitCode:  result.ExitCode,
		Truncated: result.Truncated,
	}, err
}

// mergeEnvironment preserves the caller's normal environment (and therefore
// git's normal config resolution) while replacing only the explicit
// non-interactive keys needed for safe helper invocation.
func mergeEnvironment(base, extra []string) []string {
	out := append([]string(nil), base...)
	for _, assignment := range extra {
		key, _, ok := strings.Cut(assignment, "=")
		if !ok || key == "" {
			continue
		}
		replaced := false
		for i, existing := range out {
			existingKey, _, _ := strings.Cut(existing, "=")
			if envKeyEqual(existingKey, key) {
				out[i] = assignment
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, assignment)
		}
	}
	return out
}

func envKeyEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func commandFailureDetail(prefix string, result CommandResult, err error) string {
	secrets := commandSecretValues(result.Stdout, result.Stderr)
	var text strings.Builder
	text.WriteString(prefix)
	if err != nil {
		text.WriteString(": ")
		text.WriteString(err.Error())
	} else if result.ExitCode != 0 {
		fmt.Fprintf(&text, ": exit code %d", result.ExitCode)
	}
	if result.Truncated {
		text.WriteString(": helper output exceeded the safety cap")
	}
	if stderr := strings.TrimSpace(string(result.Stderr)); stderr != "" {
		text.WriteString(": ")
		text.WriteString(stderr)
	}
	return sanitizeDetail(text.String(), secrets...)
}

// commandSecretValues finds helper-emitted password/token lines so even an
// arbitrary unprefixed token repeated on stderr is redacted exactly. Helper
// stdout is never copied into diagnostics; it is used only as a source of
// known secret values.
func commandSecretValues(buffers ...[]byte) []string {
	seen := map[string]bool{}
	var values []string
	add := func(secret string) {
		if secret == "" || len(secret) > 4096 || seen[secret] {
			return
		}
		seen[secret] = true
		values = append(values, secret)
		values = append(values, secretForms(secret)...)
	}
	for _, buffer := range buffers {
		for _, line := range strings.Split(string(buffer), "\n") {
			line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			if line == "" {
				continue
			}
			if key, value, ok := strings.Cut(line, "="); ok {
				lower := strings.ToLower(strings.TrimSpace(key))
				if lower == "password" || lower == "token" || lower == "secret" {
					add(strings.TrimSpace(value))
					continue
				}
			}
			if len(line) >= 8 && !strings.ContainsAny(line, " \t") {
				add(line)
			}
		}
	}
	return values
}

func secretForms(secret string) []string {
	values := []string{"Bearer " + secret}
	for _, username := range []string{"x-access-token", "x-bitbucket-api-token-auth", "x-token-auth"} {
		pair := username + ":" + secret
		encoded := base64.StdEncoding.EncodeToString([]byte(pair))
		values = append(values, pair, encoded, "Basic "+encoded, "Authorization: Basic "+encoded)
	}
	return values
}

func sanitizeDetail(text string, secrets ...string) string {
	text = redact.Credentials(text, secrets...)
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > maxDetailChars {
		text = text[:maxDetailChars] + "…"
	}
	return text
}
