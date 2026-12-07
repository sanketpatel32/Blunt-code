package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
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

// CredentialValidator proves that a candidate credential can read the caller's
// linked repository. The GCM ambiguity validator also performs the bounded
// pull-request read required before a Bitbucket helper credential is trusted.
type CredentialValidator func(ctx context.Context, credential Credential, repo forge.RepoRef) error

// Chain resolves one credential for one host. Every dependency is injectable
// so acceptance tests use fakes and never read real credentials, invoke real
// helpers, inspect vault contents, or make external authenticated calls.
type Chain struct {
	LookupEnv           func(string) string
	Vault               Vault
	VaultAvailable      bool
	Runner              CommandRunner
	HTTPClient          *http.Client
	CredentialValidator CredentialValidator
	GHTimeout           time.Duration
	GCMTimeout          time.Duration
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

func (c *Chain) credentialValidator() CredentialValidator {
	if c != nil && c.CredentialValidator != nil {
		return c.CredentialValidator
	}
	return func(ctx context.Context, credential Credential, repo forge.RepoRef) error {
		return ValidateRepositoryAndPRRead(ctx, credential, repo, c.HTTPClient)
	}
}

// Resolve walks the exact provider order for the host and stops at the first
// usable credential. It has no linked repository, so an ambiguous Bitbucket
// GCM credential is explicitly skipped rather than claimed. Helper failures
// are soft: they are recorded in redacted form and resolution continues down
// the chain.
func (c *Chain) Resolve(ctx context.Context, host forge.Host) (Resolution, error) {
	return c.resolve(ctx, host, nil)
}

// ResolveForRepository is the repo-aware form required for ambiguous helper
// credentials. Bitbucket GCM is selected only after the credential shape is
// proven against this exact linked repository and one bounded pull-request
// read. Higher-priority env and vault hits keep their existing behavior.
func (c *Chain) ResolveForRepository(ctx context.Context, host forge.Host, repo forge.RepoRef) (Resolution, error) {
	if host != forge.HostGitHub && host != forge.HostBitbucket {
		return Resolution{}, fmt.Errorf("unsupported forge host %q", host)
	}
	if !strings.EqualFold(string(repo.Host), string(host)) {
		return Resolution{}, fmt.Errorf("repository host %q does not match credential host %q", repo.Host, host)
	}
	return c.resolve(ctx, host, &repo)
}

func (c *Chain) resolve(ctx context.Context, host forge.Host, repo *forge.RepoRef) (Resolution, error) {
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
		if repo == nil {
			add(SourceGCM, OutcomeSkipped, "Bitbucket GCM requires a linked repository for credential validation")
		} else {
			credential, detail, ok = c.resolveBitbucketGCM(ctx, *repo)
			if ok {
				return hit(credential)
			}
			if detail != "" {
				add(SourceGCM, OutcomeError, detail)
			} else {
				add(SourceGCM, OutcomeMiss, "")
			}
		}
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
	_, password, detail, ok := c.fillGCM(ctx, host)
	if !ok {
		return Credential{}, detail, false
	}
	credential := Credential{Host: host, Kind: KindGitHubToken, Token: password, Source: SourceGCM}
	if err := credential.Validate(); err != nil {
		return Credential{}, "git credential fill returned an unusable credential", false
	}
	return credential, "", true
}

// fillGCM performs the only credential-helper read shared by GitHub and
// Bitbucket. It uses the user's normal git configuration, supplies the query
// on stdin, disables prompts, and keeps both output and execution bounded.
func (c *Chain) fillGCM(ctx context.Context, host forge.Host) (username, password, detail string, ok bool) {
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
			return "", "", "", false
		}
		return "", "", commandFailureDetail("git credential fill failed", result, err), false
	}
	if result.ExitCode != 0 || result.Truncated {
		return "", "", commandFailureDetail("git credential fill failed", result, nil), false
	}
	username, password = parseCredentialFill(result.Stdout)
	return username, password, "", true
}

// resolveBitbucketGCM disambiguates GCM's intentionally opaque Bitbucket
// credential by proof, not by username shape. The verified OAuth/access-token
// shape is tried first as Bearer. A documented Basic user-API-token candidate
// is possible only when the helper supplied an actual email address. A
// candidate is selected only after the linked repository and bounded PR read
// both succeed; otherwise resolution falls through to anonymous.
func (c *Chain) resolveBitbucketGCM(ctx context.Context, repo forge.RepoRef) (Credential, string, bool) {
	username, password, detail, ok := c.fillGCM(ctx, forge.HostBitbucket)
	if !ok {
		return Credential{}, detail, false
	}
	candidates := bitbucketGCMCandidates(username, password)
	if len(candidates) == 0 {
		return Credential{}, "git credential fill did not return a supported Bitbucket credential", false
	}
	validator := c.credentialValidator()
	failures := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		validateCtx, cancel := context.WithTimeout(ctx, c.gcmTimeout())
		err := validator(validateCtx, candidate, repo)
		cancel()
		if err == nil {
			return candidate, "", true
		}
		label := "Bearer"
		if candidate.Kind == KindBitbucketUserToken {
			label = "Basic"
		}
		failures = append(failures, label+": "+err.Error())
	}
	detail = "Bitbucket GCM credential failed linked repository/pull-request validation"
	if len(failures) > 0 {
		detail += " (" + strings.Join(failures, "; ") + ")"
	}
	return Credential{}, sanitizeDetail(detail, bitbucketGCMSecrets(username, password)...), false
}

func bitbucketGCMCandidates(username, password string) []Credential {
	candidates := make([]Credential, 0, 2)
	// An email helper username means the password is most likely a user API
	// token, which the spec wires as Basic email:token / x-bitbucket-api-token-auth.
	// Atlassian also accepts user API tokens as Bearer, so trying Bearer first
	// would misclassify them as identity-less access tokens; Basic must win.
	if isEmailAddress(username) {
		basic := Credential{Host: forge.HostBitbucket, Kind: KindBitbucketUserToken, Email: username, Token: password, Source: SourceGCM}
		if err := basic.Validate(); err == nil {
			candidates = append(candidates, basic)
		}
	}
	bearer := Credential{Host: forge.HostBitbucket, Kind: KindBitbucketAccessToken, Token: password, Source: SourceGCM}
	if err := bearer.Validate(); err == nil {
		candidates = append(candidates, bearer)
	}
	return candidates
}

func isEmailAddress(value string) bool {
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value
}

// bitbucketGCMSecrets covers every wire form a helper or validator error may
// repeat: the verified Bearer form, the documented static git usernames, and
// the ordinary username/password pairing GCM itself returns for git.
func bitbucketGCMSecrets(username, password string) []string {
	var secrets []string
	if username != "" {
		secrets = append(secrets, username)
	}
	if password == "" {
		return secrets
	}
	secrets = append(secrets, password)
	secrets = append(secrets, secretForms(password)...)
	if username != "" {
		pair := username + ":" + password
		encoded := base64.StdEncoding.EncodeToString([]byte(pair))
		secrets = append(secrets, pair, encoded, "Basic "+encoded, "Authorization: Basic "+encoded)
	}
	return secrets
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
	// Helper stderr is never copied: it is untrusted free-form text, and an
	// opaque credential embedded in prose cannot be reliably recognized for
	// redaction. The exit code and transport error still orient the user, who
	// can rerun the helper themselves for detail. stdout-derived secret forms
	// are still scrubbed from the remaining text as a belt-and-braces measure.
	secrets := commandSecretValues(result.Stdout)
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
	if len(result.Stderr) > 0 {
		text.WriteString(": helper wrote stderr (not shown)")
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
