package gitx

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode"

	"bluntcode/internal/process"
)

// Isolated bare-repository operations are the only git operations trusted
// with pull-request content. Their environment is built from an allowlist;
// unlike gitEnv, nothing else in the parent process environment survives.
// In particular GIT_DIR, GIT_WORK_TREE, GIT_INDEX_FILE, GIT_SSL_NO_VERIFY,
// GIT_TRACE*, GIT_TEMPLATE_DIR, GIT_ASKPASS and credential-helper state cannot
// leak into a store operation.
var isolatedSupportOnce struct {
	sync.Once
	config string
	hooks  string
	err    error
}

func isolatedSupportPaths() (configFile, hooksDir string, err error) {
	isolatedSupportOnce.Do(func() {
		root, err := os.MkdirTemp("", "bluntcode-gitx-isolated-")
		if err != nil {
			isolatedSupportOnce.err = err
			return
		}
		configFile = filepath.Join(root, "empty-config")
		hooksDir = filepath.Join(root, "empty-hooks")
		if err = os.WriteFile(configFile, nil, 0o600); err != nil {
			isolatedSupportOnce.err = err
			return
		}
		if err = os.MkdirAll(hooksDir, 0o700); err != nil {
			isolatedSupportOnce.err = err
			return
		}
		isolatedSupportOnce.config = configFile
		isolatedSupportOnce.hooks = hooksDir
	})
	return isolatedSupportOnce.config, isolatedSupportOnce.hooks, isolatedSupportOnce.err
}

func isolatedBaseEnv() []string {
	// Keep only the platform pieces git needs. Proxy variables remain because
	// corporate networks require them; TLS verification is forced separately.
	keys := []string{"PATH", "SYSTEMROOT", "TEMP", "TMP", "HOME", "USERPROFILE", "LANG", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY"}
	env := make([]string, 0, len(keys)+8)
	for _, key := range keys {
		if value, ok := lookupEnvCaseInsensitive(key); ok {
			env = append(env, key+"="+value)
		}
	}
	configFile, _, _ := isolatedSupportPaths()
	return append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+configFile,
	)
}

func lookupEnvCaseInsensitive(key string) (string, bool) {
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		if strings.EqualFold(name, key) {
			return value, true
		}
	}
	return "", false
}

func isolatedGitEnv(extra []string) []string {
	env := isolatedBaseEnv()
	// extra is internal-only (currently the exact host-scoped extraheader
	// triple). Append it after the fixed values so the fixed security keys are
	// visible to tests in one deterministic prefix; duplicate-key resolution is
	// deliberately left to the operating system because callers never pass any.
	return append(env, extra...)
}

func isolatedConfigArgs() []string {
	configFile, hooksDir, err := isolatedSupportPaths()
	if err != nil {
		// The process will fail before use; include no mutable fallback path.
		return []string{"core.hooksPath=" + string(filepath.Separator) + "definitely-unavailable"}
	}
	args := []string{
		"http.sslVerify=true",
		"core.hooksPath=" + hooksDir,
		"http.followRedirects=false",
		"protocol.allow=never",
		"protocol.https.allow=always",
		"credential.helper=",
		"fetch.fsckObjects=true",
	}
	_ = configFile // environment carries the empty global config
	if runtime.GOOS == "windows" {
		args = append(args, windowsSystemSSLConfig()...)
	}
	return args
}

// windowsSystemSSLConfig copies exactly the two TLS transport settings Git
// for Windows normally keeps in system config. Everything else in system
// config remains invisible under GIT_CONFIG_NOSYSTEM.
func windowsSystemSSLConfig() []string {
	var out []string
	for _, key := range []string{"http.sslBackend", "http.sslCAInfo"} {
		result, err := process.Run(context.Background(), process.Request{
			Command: "git",
			Args:    []string{"config", "--system", "--get", "--", key},
			Env:     isolatedBaseEnvWithoutNoSystem(),
		})
		if err != nil || result.ExitCode != 0 || result.Truncated {
			continue
		}
		value := strings.TrimSpace(string(result.Stdout))
		if value == "" || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			continue
		}
		out = append(out, key+"="+value)
	}
	return out
}

func isolatedBaseEnvWithoutNoSystem() []string {
	env := isolatedBaseEnv()
	out := env[:0]
	for _, entry := range env {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_CONFIG_NOSYSTEM=") {
			out = append(out, entry)
		}
	}
	return out
}

func bareGitDir(repo string) bool {
	if repo == "" {
		return false
	}
	head, err := os.Stat(filepath.Join(repo, "HEAD"))
	if err != nil || head.IsDir() {
		return false
	}
	objects, err := os.Stat(filepath.Join(repo, "objects"))
	if err != nil || !objects.IsDir() {
		return false
	}
	refs, err := os.Stat(filepath.Join(repo, "refs"))
	return err == nil && refs.IsDir()
}

func bareGitArgs(gitDir string, args ...string) []string {
	argv := make([]string, 0, len(args)+20)
	argv = append(argv, "--git-dir="+gitDir, "-c", "core.quotepath=false")
	for _, setting := range isolatedConfigArgs() {
		argv = append(argv, "-c", setting)
	}
	return append(argv, args...)
}

// RunBare executes git against an app-owned bare repository with the isolated
// environment and explicit --git-dir binding. extraEnv is reserved for the
// exact host-scoped credential header environment assembled by the PR store.
func RunBare(ctx context.Context, gitDir string, outputLimit int, extraEnv []string, args ...string) (process.Result, error) {
	if outputLimit <= 0 {
		outputLimit = defaultGitOutputLimit
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	result, err := process.Run(timeoutCtx, process.Request{
		Command:     "git",
		Args:        bareGitArgs(gitDir, args...),
		Env:         isolatedGitEnv(extraEnv),
		OutputLimit: outputLimit,
	})
	if err != nil {
		return result, fmt.Errorf("git %s: %w", commandLabel(args), err)
	}
	return result, nil
}

// RunBareChecked is RunBare with the same non-zero/truncation rules as
// runGitChecked. Output is redacted, including credential forms supplied by
// the store through redact.Credentials' known-value argument at call sites.
func RunBareChecked(ctx context.Context, gitDir string, outputLimit int, extraEnv []string, args ...string) ([]byte, error) {
	result, err := RunBare(ctx, gitDir, outputLimit, extraEnv, args...)
	if err != nil {
		return nil, err
	}
	if result.ExitCode != 0 {
		return nil, gitExitError(args, result)
	}
	if result.Truncated {
		return nil, fmt.Errorf("git %s: output exceeded %d bytes", commandLabel(args), outputLimit)
	}
	return result.Stdout, nil
}
