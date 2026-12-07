package main

import (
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

	"bluntcode/internal/gitx"
	"bluntcode/internal/instance"
	"bluntcode/internal/repoconfig"
	"bluntcode/internal/scans"
	"bluntcode/internal/workspace"
)

const hookUsage = "usage: bluntcode hook <install|uninstall|run> [args]"
const hookInstallUsage = "usage: bluntcode hook install [--pre-commit] [--pre-push] [--force] [path]"
const hookMarker = "# bluntcode-hook: v1"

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
	if len(args) != 1 || (args[0] != "pre-commit" && args[0] != "pre-push") {
		fmt.Fprintln(stderr, "usage: bluntcode hook run <pre-commit|pre-push>")
		return 2
	}
	if args[0] == "pre-push" {
		fmt.Fprintln(stderr, "bluntcode hook: pre-push scanning is not implemented yet; allowing push")
		return 0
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

func applyHookRepoConfig(cfg scanConfig, root, workspaceProfile string, stderr io.Writer) (scanConfig, error) {
	repoCfg, warnings, err := repoconfig.LoadRoot(root)
	for _, key := range warnings {
		fmt.Fprintf(stderr, "bluntcode hook: warning: ignoring unknown .bluntcode.yml key %s\n", terminalSafe(key))
	}
	if err != nil {
		return scanConfig{}, err
	}
	resolved := repoconfig.ResolvePreCommitHook(repoCfg, repoconfig.WorkspaceSettings{Profile: workspaceProfile})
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
	return applyScanRepoConfig(cfg, root, workspaceProfile, stderr)
}

func hookScanExit(result scanRunResult, onTimeout string, stderr io.Writer) int {
	if result.timedOut && onTimeout == repoconfig.OnTimeoutAllow {
		fmt.Fprintln(stderr, "bluntcode hook: scan timed out; allowing commit because hooks.pre_commit.on_timeout is allow")
		return 0
	}
	return result.code
}
