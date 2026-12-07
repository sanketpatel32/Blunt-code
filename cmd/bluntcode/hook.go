package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"bluntcode/internal/core"
	"bluntcode/internal/gitx"
	"bluntcode/internal/instance"
	"bluntcode/internal/repoconfig"
	"bluntcode/internal/scans"
	"bluntcode/internal/workspace"
)

const hookUsage = "usage: bluntcode hook <install|uninstall|run> [args]"
const hookInstallUsage = "usage: bluntcode hook install [--pre-commit] [--pre-push] [--force] [path]"
const hookMarker = "# bluntcode-hook: v1"

const (
	prePushMaxRefs      = 1024
	prePushMaxLineBytes = 64 << 10
)

var hookStdin io.Reader = os.Stdin

type prePushRef struct {
	localRef  string
	localOID  string
	remoteRef string
	remoteOID string
}

type hookInstallConfig struct {
	path      string
	preCommit bool
	prePush   bool
	force     bool
}

func runHook(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, hookUsage)
		return 2
	}
	switch args[0] {
	case "install":
		return runHookInstallCommand(args[1:], stdout, stderr)
	case "uninstall":
		return runHookUninstallCommand(args[1:], stdout, stderr)
	case "run":
		return runHookRunCommand(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		fmt.Fprintln(stdout, hookUsage)
		fmt.Fprintln(stdout, "  "+hookInstallUsage)
		fmt.Fprintln(stdout, "  usage: bluntcode hook uninstall [--pre-commit] [--pre-push] [path]")
		fmt.Fprintln(stdout, "  usage: bluntcode hook run <pre-commit|pre-push>")
		return 0
	default:
		fmt.Fprintf(stderr, "bluntcode hook: unknown action %q\n", args[0])
		fmt.Fprintln(stderr, hookUsage)
		return 2
	}
}

func parseHookInstallFlags(action string, args []string, errOut io.Writer) (hookInstallConfig, error) {
	flags := flag.NewFlagSet("hook "+action, flag.ContinueOnError)
	flags.SetOutput(errOut)
	var cfg hookInstallConfig
	flags.BoolVar(&cfg.preCommit, "pre-commit", false, "install the pre-commit hook")
	flags.BoolVar(&cfg.prePush, "pre-push", false, "install the pre-push hook")
	if action == "install" {
		flags.BoolVar(&cfg.force, "force", false, "overwrite an existing foreign hook")
	}
	flags.Usage = func() {
		fmt.Fprintf(errOut, "usage: bluntcode hook %s [--pre-commit] [--pre-push]", action)
		if action == "install" {
			fmt.Fprint(errOut, " [--force]")
		}
		fmt.Fprintln(errOut, " [path]")
	}
	positional, err := collectPositionals(flags, args)
	if err != nil {
		return hookInstallConfig{}, err
	}
	if len(positional) > 1 {
		flags.Usage()
		return hookInstallConfig{}, fmt.Errorf("hook %s accepts at most one path", action)
	}
	cfg.path = "."
	if len(positional) == 1 {
		cfg.path = positional[0]
	}
	if !cfg.preCommit && !cfg.prePush {
		cfg.preCommit = true
	}
	return cfg, nil
}

func runHookInstallCommand(args []string, stdout, stderr io.Writer) int {
	cfg, err := parseHookInstallFlags("install", args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	root, hooksDir, err := hookGitDirs(cfg.path)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook install: %v\n", err)
		return 1
	}
	exe, err := hookExecutable()
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook install: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(hooksDir, 0o700); err != nil {
		fmt.Fprintf(stderr, "bluntcode hook install: create hooks directory: %v\n", err)
		return 1
	}
	failed := false
	for _, name := range selectedHooks(cfg) {
		path := filepath.Join(hooksDir, name)
		existing, readErr := os.ReadFile(path)
		exists := readErr == nil
		if readErr != nil && !os.IsNotExist(readErr) {
			fmt.Fprintf(stderr, "bluntcode hook install: read %s: %v\n", path, readErr)
			failed = true
			continue
		}
		owned := exists && bytes.Contains(existing, []byte(hookMarker))
		if exists && !owned && !cfg.force {
			fmt.Fprintf(stderr, "bluntcode hook install: refusing to overwrite existing %s hook at %s\n", name, path)
			fmt.Fprintf(stderr, "chain it with: %s\n", hookChainSnippet(exe, name))
			failed = true
			continue
		}
		if err := writeOwnedHook(path, exe, name); err != nil {
			fmt.Fprintf(stderr, "bluntcode hook install: write %s: %v\n", path, err)
			failed = true
			continue
		}
		verb := "installed"
		if exists {
			verb = "updated"
		}
		fmt.Fprintf(stdout, "%s %s hook in %s\n", verb, name, root)
	}
	if failed {
		return 1
	}
	return 0
}

func runHookUninstallCommand(args []string, stdout, stderr io.Writer) int {
	cfg, err := parseHookInstallFlags("uninstall", args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	_, hooksDir, err := hookGitDirs(cfg.path)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook uninstall: %v\n", err)
		return 1
	}
	failed := false
	for _, name := range selectedHooks(cfg) {
		path := filepath.Join(hooksDir, name)
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			fmt.Fprintf(stdout, "%s hook is not installed\n", name)
			continue
		}
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode hook uninstall: read %s: %v\n", path, err)
			failed = true
			continue
		}
		if !bytes.Contains(data, []byte(hookMarker)) {
			fmt.Fprintf(stderr, "bluntcode hook uninstall: leaving foreign %s hook at %s unchanged\n", name, path)
			failed = true
			continue
		}
		if err := os.Remove(path); err != nil {
			fmt.Fprintf(stderr, "bluntcode hook uninstall: remove %s: %v\n", path, err)
			failed = true
			continue
		}
		fmt.Fprintf(stdout, "removed %s hook\n", name)
	}
	if failed {
		return 1
	}
	return 0
}

func hookGitDirs(start string) (root, hooksDir string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	root, err = gitx.WorktreeRoot(ctx, start)
	if err != nil {
		return "", "", fmt.Errorf("resolve repository root: %w", err)
	}
	hooksDir, err = gitx.GitPath(ctx, root, "hooks")
	if err != nil {
		return "", "", fmt.Errorf("resolve hooks directory: %w", err)
	}
	return root, hooksDir, nil
}

func selectedHooks(cfg hookInstallConfig) []string {
	var names []string
	if cfg.preCommit {
		names = append(names, "pre-commit")
	}
	if cfg.prePush {
		names = append(names, "pre-push")
	}
	return names
}

var hookExecutable = func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	abs, err := filepath.Abs(exe)
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	return filepath.ToSlash(abs), nil
}

func writeOwnedHook(path, exe, name string) error {
	content := "#!/bin/sh\n" + hookMarker + "\nexec " + shQuote(exe) + " hook run " + name + " \"$@\"\n"
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		return err
	}
	return os.Chmod(path, 0o700)
}

func hookChainSnippet(exe, name string) string {
	return shQuote(exe) + " hook run " + name + " \"$@\" || exit $?"
}

func shQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func runHookRunCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "pre-commit" && args[0] != "pre-push") {
		fmt.Fprintln(stderr, "usage: bluntcode hook run <pre-commit|pre-push>")
		return 2
	}
	if args[0] == "pre-push" {
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: bluntcode hook run pre-push <remote> [url]")
			return 2
		}
		return runPrePushHook(args[1], stdout, stderr)
	}
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: bluntcode hook run pre-commit")
		return 2
	}
	return runPreCommitHook(stdout, stderr)
}

func hookIndexContent(ctx context.Context, root string) ([]byte, error) {
	raw := os.Getenv("GIT_INDEX_FILE")
	if raw == "" {
		return nil, nil
	}
	indexPath := filepath.FromSlash(raw)
	if !filepath.IsAbs(indexPath) {
		indexPath = filepath.Join(root, indexPath)
	}
	indexPath = filepath.Clean(indexPath)
	gitDir, err := gitx.GitDir(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("resolve default index: %w", err)
	}
	defaultIndex := filepath.Join(gitDir, "index")
	if workspace.CanonicalKey(indexPath) == workspace.CanonicalKey(defaultIndex) {
		return nil, nil
	}
	info, err := os.Stat(indexPath)
	if err != nil {
		return nil, fmt.Errorf("read committing index %q: %w", indexPath, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("read committing index %q: not a regular file", indexPath)
	}
	if info.Size() > scans.MaxDiffIndexContentBytes {
		return nil, fmt.Errorf("committing index %q exceeds the %d MiB handoff cap", indexPath, scans.MaxDiffIndexContentBytes/(1<<20))
	}
	file, err := os.Open(indexPath)
	if err != nil {
		return nil, fmt.Errorf("read committing index %q: %w", indexPath, err)
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, scans.MaxDiffIndexContentBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read committing index %q: %w", indexPath, err)
	}
	if len(content) > scans.MaxDiffIndexContentBytes {
		return nil, fmt.Errorf("committing index %q exceeds the %d MiB handoff cap", indexPath, scans.MaxDiffIndexContentBytes/(1<<20))
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("committing index %q is empty", indexPath)
	}
	return content, nil
}

func runPreCommitHook(stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook: resolve working directory: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	root, err := gitx.WorktreeRoot(ctx, cwd)
	cancel()
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook: resolve repository root: %v\n", err)
		return 1
	}
	cfg := scanConfig{
		path:            root,
		profile:         "standard",
		timeout:         time.Minute,
		quiet:           true,
		githubCap:       10,
		diff:            "HEAD",
		head:            gitx.SourceIndex,
		diffNoMergeBase: true,
		hookPreCommit:   true,
	}
	app, release, err := openScanCore()
	if err != nil {
		if errors.Is(err, instance.ErrAlreadyRunning) {
			indexCtx, indexCancel := context.WithTimeout(context.Background(), 10*time.Second)
			indexContent, indexErr := hookIndexContent(indexCtx, root)
			indexCancel()
			if indexErr != nil {
				fmt.Fprintf(stderr, "bluntcode hook: cannot hand off the committing index: %v\n", indexErr)
				return 3
			}
			cfg.indexContent = indexContent
			result, handled, effective := runRemoteScanDetailedWithInterrupts(cfg, stdout, stderr, nil)
			if !handled {
				fmt.Fprintln(stderr, "bluntcode hook: another Blunt Code process is using the data directory and did not accept the API handoff; close it and retry")
				return 3
			}
			return hookScanExit(result, effective.hookOnTimeout, stderr)
		}
		fmt.Fprintf(stderr, "bluntcode hook: %v\n", err)
		return 3
	}
	defer release()
	work, err := ensureWorkspace(context.Background(), app.db, root)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook: %v\n", err)
		return 3
	}
	cfg, err = applyHookRepoConfig(cfg, work.RootPath, work.DefaultProfile, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook: %v\n", err)
		fmt.Fprintln(stderr, "usage: .bluntcode.yml hooks.pre_commit values must be valid")
		return 2
	}
	interrupt := make(chan os.Signal, 2)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	result := runSingleScan(app, cfg, work, scans.Baseline{}, stdout, stderr, interrupt)
	return hookScanExit(result, cfg.hookOnTimeout, stderr)
}

func runPrePushHook(remote string, stdout, stderr io.Writer) int {
	if !validPrePushRemoteName(remote) {
		fmt.Fprintf(stderr, "bluntcode hook: remote name %q is invalid\n", remote)
		return 2
	}
	refs, err := readPrePushRefs(hookStdin)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook: %v\n", err)
		return 3
	}
	actionable := make([]prePushRef, 0, len(refs))
	for _, ref := range refs {
		if !isZeroObjectID(ref.localOID) && !strings.EqualFold(ref.localOID, ref.remoteOID) {
			actionable = append(actionable, ref)
		}
	}
	if len(actionable) == 0 {
		return 0
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook: resolve working directory: %v\n", err)
		return 3
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	root, err := gitx.WorktreeRoot(ctx, cwd)
	cancel()
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode hook: resolve repository root: %v\n", err)
		return 3
	}
	cfg := scanConfig{
		path:            root,
		profile:         "standard",
		timeout:         time.Minute,
		quiet:           true,
		githubCap:       10,
		diffNoMergeBase: true,
		hookPrePush:     true,
	}
	app, release, err := openScanCore()
	remoteMode := false
	var work core.Workspace
	if err != nil {
		if !errors.Is(err, instance.ErrAlreadyRunning) {
			fmt.Fprintf(stderr, "bluntcode hook: %v\n", err)
			return 3
		}
		remoteMode = true
	} else {
		defer release()
		work, err = ensureWorkspace(context.Background(), app.db, root)
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode hook: %v\n", err)
			return 3
		}
		cfg, err = applyPrePushHookRepoConfig(cfg, work.RootPath, work.DefaultProfile, stderr)
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode hook: %v\n", err)
			fmt.Fprintln(stderr, "usage: .bluntcode.yml hooks.pre_push values must be valid")
			return 2
		}
	}
	interrupt := make(chan os.Signal, 2)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	worst := 0
	for _, ref := range actionable {
		base, err := resolvePrePushBase(context.Background(), root, remote, ref)
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode hook: %s: %v\n", ref.localRef, err)
			worst = worstHookExit(worst, 3)
			continue
		}
		scanCfg := cfg
		scanCfg.diff = base
		scanCfg.head = ref.localOID
		var result scanRunResult
		effective := scanCfg
		if remoteMode {
			var handled bool
			result, handled, effective = runRemoteScanDetailedWithInterrupts(scanCfg, stdout, stderr, interrupt)
			if !handled {
				fmt.Fprintln(stderr, "bluntcode hook: another Blunt Code process is using the data directory and did not accept the API handoff; close it and retry")
				return 3
			}
		} else {
			result = runSingleScan(app, scanCfg, work, scans.Baseline{}, stdout, stderr, interrupt)
		}
		code := hookScanExitFor(result, effective.hookOnTimeout, stderr, "push", "hooks.pre_push")
		if code == 2 {
			return 2
		}
		worst = worstHookExit(worst, code)
	}
	if worst != 0 {
		fmt.Fprintln(stderr, "bluntcode hook: push blocked; use git push --no-verify to bypass")
	}
	return worst
}

func readPrePushRefs(r io.Reader) ([]prePushRef, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), prePushMaxLineBytes)
	refs := make([]prePushRef, 0)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		if len(refs) >= prePushMaxRefs {
			return nil, fmt.Errorf("pre-push input exceeds %d refs", prePushMaxRefs)
		}
		parts := strings.Fields(scanner.Text())
		if len(parts) != 4 {
			return nil, fmt.Errorf("malformed pre-push input line %d", lineNumber)
		}
		if !validPrePushObjectID(parts[1]) || !validPrePushObjectID(parts[3]) {
			return nil, fmt.Errorf("invalid object id on pre-push input line %d", lineNumber)
		}
		refs = append(refs, prePushRef{localRef: parts[0], localOID: parts[1], remoteRef: parts[2], remoteOID: parts[3]})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read pre-push input: %w", err)
	}
	return refs, nil
}

func validPrePushObjectID(oid string) bool {
	if len(oid) != 40 && len(oid) != 64 {
		return false
	}
	for _, c := range oid {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func isZeroObjectID(oid string) bool {
	if !validPrePushObjectID(oid) {
		return false
	}
	for _, c := range oid {
		if c != '0' {
			return false
		}
	}
	return true
}

func validPrePushRemoteName(remote string) bool {
	if remote == "" || strings.HasPrefix(remote, "-") || strings.Contains(remote, "..") || strings.Contains(remote, "@{") || strings.HasSuffix(remote, ".lock") || strings.HasPrefix(remote, "/") || strings.HasSuffix(remote, "/") || strings.Contains(remote, "//") {
		return false
	}
	for _, r := range remote {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) || strings.ContainsRune(" ~^:?*[\\", r) {
			return false
		}
	}
	for _, segment := range strings.Split(remote, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".") {
			return false
		}
	}
	return true
}

func resolvePrePushBase(ctx context.Context, repo, remote string, ref prePushRef) (string, error) {
	if !isZeroObjectID(ref.remoteOID) {
		_, err := gitx.RevParse(ctx, repo, ref.remoteOID)
		if err == nil {
			return ref.remoteOID, nil
		}
		if !errors.Is(err, gitx.ErrRevisionNotFound) {
			return "", fmt.Errorf("verify remote tip: %w", err)
		}
	}
	// Only remote-tracking refs prove the remote already has a commit; local
	// branches may hold unpushed work. HEAD is a symref git follows here.
	for _, candidate := range []string{"refs/remotes/" + remote + "/HEAD", "refs/remotes/" + remote + "/main", "refs/remotes/" + remote + "/master"} {
		if _, err := gitx.RevParse(ctx, repo, candidate); err != nil {
			if errors.Is(err, gitx.ErrRevisionNotFound) {
				continue
			}
			return "", fmt.Errorf("resolve merge-base candidate %s: %w", candidate, err)
		}
		base, err := gitx.MergeBase(ctx, repo, candidate, ref.localOID)
		if err != nil {
			if errors.Is(err, gitx.ErrNoMergeBase) {
				continue
			}
			return "", fmt.Errorf("compute merge-base with %s: %w", candidate, err)
		}
		if base != "" {
			return base, nil
		}
	}
	// Nothing the remote is known to have: every file at the pushed tip is new.
	return gitx.EmptyTree, nil
}

func worstHookExit(current, next int) int {
	if next > current {
		return next
	}
	return current
}

func applyHookRepoConfig(cfg scanConfig, root, workspaceProfile string, stderr io.Writer) (scanConfig, error) {
	return applyConfiguredHookRepoConfig(cfg, root, workspaceProfile, stderr, false)
}

func applyPrePushHookRepoConfig(cfg scanConfig, root, workspaceProfile string, stderr io.Writer) (scanConfig, error) {
	return applyConfiguredHookRepoConfig(cfg, root, workspaceProfile, stderr, true)
}

func applyConfiguredHookRepoConfig(cfg scanConfig, root, workspaceProfile string, stderr io.Writer, prePush bool) (scanConfig, error) {
	repoCfg, warnings, err := repoconfig.LoadRoot(root)
	for _, key := range warnings {
		fmt.Fprintf(stderr, "bluntcode hook: warning: ignoring unknown .bluntcode.yml key %s\n", terminalSafe(key))
	}
	if err != nil {
		return scanConfig{}, err
	}
	workspace := repoconfig.WorkspaceSettings{Profile: workspaceProfile}
	resolved := repoconfig.ResolvePreCommitHook(repoCfg, workspace)
	if prePush {
		resolved = repoconfig.ResolvePrePushHook(repoCfg, workspace)
	}
	cfg.profile = resolved.Profile
	cfg.gate = resolved.Gate
	cfg.timeout = resolved.Timeout
	cfg.hookOnTimeout = resolved.OnTimeout
	return cfg, nil
}

func applyScanEntryRepoConfig(cfg scanConfig, root, workspaceProfile string, stderr io.Writer) (scanConfig, error) {
	if cfg.hookPreCommit {
		return applyHookRepoConfig(cfg, root, workspaceProfile, stderr)
	}
	if cfg.hookPrePush {
		return applyPrePushHookRepoConfig(cfg, root, workspaceProfile, stderr)
	}
	return applyScanRepoConfig(cfg, root, workspaceProfile, stderr)
}

func hookScanExit(result scanRunResult, onTimeout string, stderr io.Writer) int {
	return hookScanExitFor(result, onTimeout, stderr, "commit", "hooks.pre_commit")
}

func hookScanExitFor(result scanRunResult, onTimeout string, stderr io.Writer, operation, configKey string) int {
	if result.timedOut && onTimeout == repoconfig.OnTimeoutAllow {
		fmt.Fprintf(stderr, "bluntcode hook: scan timed out; allowing %s because %s.on_timeout is allow\n", operation, configKey)
		return 0
	}
	return result.code
}
