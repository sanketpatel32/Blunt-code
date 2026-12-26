package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"time"

	"bluntcode/internal/agentmcp"
	"bluntcode/internal/config"
	"bluntcode/internal/core"
	"bluntcode/internal/instance"
	"bluntcode/internal/scans"
	"bluntcode/internal/workspace"
)

const mcpUsage = "usage: bluntcode mcp --workspace <directory> [--profile local|quick|standard|deep]"

func printMCPDoc(w io.Writer) {
	fmt.Fprintln(w, mcpUsage)
	fmt.Fprintln(w, "Serve MCP over stdin/stdout for one repository. Local works offline. Other profiles can download tools or use external services.")
	fmt.Fprintln(w, "Read all unsuppressed occurrences with list_findings. Only issues marked claimable support automatic verification.")
	fmt.Fprintln(w, "Use scan, list_issues and claim_issue. File reservations last 30 minutes. See list_claims, preview with check_fix, then verify_fix or release_issue.")
}

func runMCP(args []string, in io.Reader, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("workspace", "", "repository root")
	profile := flags.String("profile", "local", "local, quick, standard or deep")
	flags.Usage = func() { printMCPDoc(stderr) }
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	root, err := workspace.NormalizeRoot(*path)
	if err != nil || filepath.Dir(root) == root || flags.NArg() != 0 || !slices.Contains([]string{"local", "quick", "standard", "deep"}, *profile) {
		fmt.Fprintln(stderr, "Choose an existing project directory and a supported profile.")
		printMCPDoc(stderr)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	guard, err := lockMCPStartup(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	cli, closeDB, err := openDBOnly()
	if err != nil {
		guard.Close()
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer closeDB()
	work, err := ensureWorkspace(ctx, cli.db, root)
	guard.Close()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	server := agentmcp.New(cli.db, work, *profile, func(ctx context.Context, incremental bool) string {
		return scanForMCP(ctx, work, *profile, incremental)
	})
	if err := server.Serve(ctx, in, out); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(stderr, "bluntcode mcp:", err)
		return 1
	}
	return 0
}

// Several clients may launch against an empty data directory at once.
// Serialize WAL initialization, migrations and workspace creation using
// a separate lock so an open desktop never blocks MCP connections.
func lockMCPStartup(ctx context.Context) (*instance.Guard, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		guard, err := instance.Acquire(paths.TempDir)
		if !errors.Is(err, instance.ErrAlreadyRunning) {
			return guard, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
}

// Hold the instance lock only for the scan. If the desktop owns it, start
// a distinct scan there. Never attach to (or cancel) someone else's scan.
func scanForMCP(ctx context.Context, work core.Workspace, profile string, incremental bool) string {
	cfg := scanConfig{profile: profile, profileSet: true, incremental: incremental, idOnly: true, path: work.RootPath, quiet: true, timeout: 5 * time.Minute}
	interrupts := make(chan os.Signal, 1)
	stop := context.AfterFunc(ctx, func() { interrupts <- os.Interrupt })
	defer stop()
	app, release, err := openScanCore()
	if err == nil {
		defer release()
		current, err := app.db.Workspace(ctx, work.ID)
		if err != nil || current.RootPath != work.RootPath {
			return ""
		}
		result := runSingleScan(app, cfg, current, scans.Baseline{}, io.Discard, io.Discard, interrupts)
		return result.scanID
	}
	if !errors.Is(err, instance.ErrAlreadyRunning) {
		return ""
	}
	client, ok := remoteClientFor(ctx)
	if !ok {
		return ""
	}
	payload, _ := json.Marshal(map[string]any{"profile": profile, "incremental": incremental})
	status, body, err := client.request(ctx, http.MethodPost, "api/v1/workspaces/"+work.ID+"/scans", string(payload))
	var started remoteScan
	if err != nil || status < 200 || status >= 300 || json.Unmarshal(body, &started) != nil || started.ID == "" {
		return ""
	}
	remote := remoteWorkspace{ID: work.ID, RootPath: work.RootPath, Name: work.Name}
	result, _ := finishRemoteScan(context.Background(), client, cfg, remote, started.ID, false, interrupts, io.Discard, io.Discard)
	if result.scanID != started.ID || result.timedOut {
		return ""
	}
	return result.scanID
}
