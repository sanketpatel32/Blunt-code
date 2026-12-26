package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"bluntcode/internal/api"
	"bluntcode/internal/build"
	"bluntcode/internal/config"
	"bluntcode/internal/doctor"
	"bluntcode/internal/instance"
	"bluntcode/internal/tools"
)

const version = build.Version // single source: internal/build/version.go

// defaultPort is the stable loopback port the app binds when --port is not
// given, so bookmarks, history entries, and pinned tabs survive restarts.
// --port 0 keeps the old free-port behavior; an explicit --port N is honored,
// and when that port already serves Blunt Code the new process hands off to
// the running instance instead of starting a second server.
const defaultPort = 8787

//go:embed static/*
var staticFiles embed.FS

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "doctor":
			runDoctor(os.Args[2:])
			return
		case "config":
			runConfig(os.Args[2:])
			return
		case "scan":
			runScan(os.Args[2:])
			return
		case "hook", "hooks":
			os.Exit(runHook(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "prune":
			runPrune(os.Args[2:])
			return
		case "mcp":
			os.Exit(runMCP(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
		case "agent":
			os.Exit(runAgent(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "llm", "llms":
			os.Exit(runLLM(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "workspace", "workspaces":
			os.Exit(runWorkspace(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "findings", "finding":
			os.Exit(runFindings(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "history", "scans":
			os.Exit(runHistory(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "report", "reports":
			os.Exit(runReport(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "suppress", "suppressions":
			os.Exit(runSuppress(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "rules", "rule":
			os.Exit(runRules(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "tools", "tool":
			os.Exit(runTools(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "pentest":
			os.Exit(runPentest(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "stats":
			os.Exit(runStats(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "trends":
			os.Exit(runTrends(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "risk":
			os.Exit(runRisk(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "update":
			os.Exit(runUpdate(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "clean":
			os.Exit(runClean(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "auth":
			os.Exit(runAuth(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
			return
		case "pr":
			os.Exit(runPR(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "version", "--version", "-v":
			fmt.Println(version)
			return
		case "cli", "docs":
			os.Exit(runCLIDocs(os.Args[2:], os.Stdout, os.Stderr))
			return
		case "help", "--help", "-h":
			printHelp(os.Stdout)
			return
		}
	}
	runServer(os.Args[1:])
}

func runServer(args []string) {
	var noBrowser, showVersion bool
	var port int
	flags := flag.NewFlagSet("bluntcode", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.BoolVar(&noBrowser, "no-browser", false, "run without a desktop window")
	flags.BoolVar(&showVersion, "version", false, "print version")
	flags.IntVar(&port, "port", defaultPort, "loopback port (0 selects a free port)")
	// Flags may appear before or after the workspace path so the documented
	// `bluntcode <path> --no-browser` order works even though flag.FlagSet
	// stops at the first positional argument (the same loop parseScanFlags
	// uses).
	positional, err := collectPositionals(flags, args)
	if err != nil {
		os.Exit(2)
	}
	if showVersion {
		fmt.Println(version)
		return
	}
	if len(positional) > 1 {
		fmt.Fprintf(os.Stderr, "bluntcode: expected at most one workspace path, got %d (%s)\n", len(positional), strings.Join(positional, ", "))
		fmt.Fprintln(os.Stderr, "usage: bluntcode [--no-browser] [--port N] [path]")
		fmt.Fprintln(os.Stderr, "Run 'bluntcode help' for the full command list.")
		os.Exit(2)
	}
	workspacePath := ""
	if len(positional) == 1 {
		workspacePath = positional[0]
	}
	detached := !noBrowser && prepareDesktop()
	if err := serveApp(workspacePath, port, noBrowser, detached); err != nil {
		if detached {
			desktopError(err)
		}
		fatal(err)
	}
}

func serveApp(workspacePath string, port int, noBrowser, detached bool) error {
	// Shared bootstrap (single-instance lock, database, tool service, analyzer
	// registry, scan service) lives in bootstrap.go and is reused by `scan`.
	app, release, err := openCore()
	if err != nil {
		// A second launch while the app is already running just reveals the
		// running instance instead of stacking another server on a new port.
		if errors.Is(err, instance.ErrAlreadyRunning) && handoffToRunning(noBrowser, detached) {
			return nil
		}
		return err
	}
	defer release()
	desktopPath := "workspaces"
	if workspacePath != "" {
		work, err := ensureWorkspace(context.Background(), app.db, workspacePath)
		if err != nil {
			return err
		}
		desktopPath += "/" + work.ID
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		// The default port is taken: when its owner is a live Blunt Code
		// server (a previous launch, or one raced here), hand off to it
		// rather than failing or wandering to a random port.
		if port != 0 && handoffToPort(port, noBrowser, detached) {
			return nil
		}
		return fmt.Errorf("listen on loopback: %w", err)
	}
	defer listener.Close()
	server := api.New(app.db, app.bus, app.scans, app.toolService, app.paths, version, app.logger)
	// The per-launch API token goes to a file only this user can read (the
	// data directory lives under the user profile), so the CLI, agents, and
	// a later launch's handoff can authenticate; other local users and
	// processes that cannot read the profile cannot.
	if err := writeServerToken(server.Token()); err != nil {
		return fmt.Errorf("write API token: %w", err)
	}
	defer removeServerToken()
	bound := boundPort(listener)
	if bound != 0 {
		// Best-effort hint so a later handoff knows where this instance
		// serves; stale hints are harmless because handoff probes first.
		writeServerPort(bound)
		defer removeServerPort()
	}
	root := http.NewServeMux()
	root.Handle("/api/", server.Handler())
	root.Handle("/", api.StaticGuard(staticHandler()))
	url := "http://" + listener.Addr().String() + "/"
	desktop := !noBrowser && desktopSupported && (detached || app.settings.OpenBrowser)
	if !desktop {
		printServerURL("Blunt Code listening on ", url, server.Token())
	}
	app.logger.Info("server started", "url", url)

	// ReadTimeout covers header+body together so a client trickling a request
	// body can't hold a connection (and its DB slot) forever. WriteTimeout is
	// deliberately unset: scan progress streams over SSE with no deadline.
	httpServer := &http.Server{Handler: root, ReadTimeout: 30 * time.Second, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	// Auto-poll (A1) runs only while the app is open. Shutdown stops it
	// before scans so it cannot queue a scan into a closing service.
	watchCtx, stopWatch := context.WithCancel(context.Background())
	defer stopWatch()
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		server.RunPRWatch(watchCtx, time.Minute)
	}()
	var shutdownOnce sync.Once
	shutdown := func() {
		shutdownOnce.Do(func() {
			app.logger.Info("shutdown requested")
			stopWatch()
			<-watchDone
			stopScans(app.scans, app.logger)
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			if err := httpServer.Shutdown(shutdownCtx); err != nil {
				app.logger.Warn("HTTP shutdown failed", "error", err)
			}
		})
	}
	server.SetShutdown(shutdown)
	interrupt := make(chan os.Signal, 2)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	go func() {
		<-interrupt
		shutdown()
	}()
	served := make(chan struct{})
	var serveErr error
	go func() {
		serveErr = httpServer.Serve(listener)
		close(served)
	}()
	if desktop {
		if err := runDesktop(signInURL(url+desktopPath, server.Token()), bound, served); err != nil {
			app.logger.Error("desktop unavailable", "error", err)
			shutdown()
			return err
		}
		shutdown()
	}
	<-served
	shutdown() // wait for shutdown to finish before releasing the database
	if err := serveErr; err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// collectPositionals returns every positional argument on the command line,
// interleaved with flags in any order. flag.FlagSet stops parsing at the
// first positional, so each round collects one positional and hands the
// remainder back until the input is exhausted — the same loop
// parseScanFlags uses.
func collectPositionals(flags *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	remaining := args
	for {
		if err := flags.Parse(remaining); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, flags.Arg(0))
		remaining = flags.Args()[1:]
	}
}

const doctorUsage = "usage: bluntcode doctor [--json] [--fix]"

// doctorConfig is the validated command line of `bluntcode doctor`.
type doctorConfig struct {
	json bool
	fix  bool
}

// parseDoctorFlags parses the `bluntcode doctor` command line. --fix is a
// boolean flag (it takes no value) and combines with --json in any order.
// Parse failures and any positional argument are usage errors, exactly as
// before --fix existed.
func parseDoctorFlags(args []string, errOut io.Writer) (doctorConfig, error) {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(errOut)
	var cfg doctorConfig
	flags.BoolVar(&cfg.json, "json", false, "write JSON diagnostics")
	flags.BoolVar(&cfg.fix, "fix", false, "repair mechanical problems (missing data directories, stale local Semgrep rules, interrupted-install leftovers); repairs are refused while another Blunt Code process holds the data directory")
	if err := flags.Parse(args); err != nil {
		return doctorConfig{}, err
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(errOut, doctorUsage)
		return doctorConfig{}, fmt.Errorf("doctor takes no positional arguments")
	}
	return cfg, nil
}

func runDoctor(args []string) {
	cfg, err := parseDoctorFlags(args, os.Stderr)
	if err != nil {
		os.Exit(2)
	}
	paths, err := config.DefaultPaths()
	if err != nil {
		fatal(err)
	}
	manifest, err := tools.DefaultManifest()
	if err != nil {
		fatal(fmt.Errorf("load embedded tool manifest: %w", err))
	}
	result := doctor.Run(context.Background(), doctor.Options{
		Version: version,
		Paths:   paths,
		Tools:   tools.NewService(paths.ToolsDir, manifest, true),
		Fix:     cfg.fix,
	})
	if cfg.json {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(result); err != nil {
			fatal(fmt.Errorf("write diagnostics: %w", err))
		}
	} else {
		result.WriteHuman(os.Stdout)
	}
	if code := result.ExitCode(); code != 0 {
		os.Exit(code)
	}
}

// staticCSP replaces the baseline Content-Security-Policy that the security
// middleware in internal/api sets via api.StaticGuard. Only the UI needs the
// extras; API responses keep the strict baseline. The baseline guarantees are
// preserved (default-src 'self', frame-ancestors 'none'); script-src pins the
// SHA-256 of the inline theme-bootstrap script in web/index.html (the built
// cmd/bluntcode/static/index.html carries the identical bytes), so the theme
// applies at first paint without re-opening scripts to 'unsafe-inline'.
// style-src needs 'unsafe-inline' because Radix UI positions dropdowns with
// inline style attributes. If the bootstrap script changes, recompute the
// hash over the exact bytes between <script> and </script>;
// TestStaticCSPPinsEveryInlineScript fails until you do.
const staticCSP = "default-src 'self'; script-src 'self' 'sha256-e/YIZ0VMxflgj+hz2ppg3WyrCCHpLmimSugXJV2Let4=' 'sha256-iOdmHQ5cJzZc7Qaz65AsPWYgOseFSOBpZEq1kUkgAgg='; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'"

// Cache policy for the embedded UI. Bundle names under /assets/ carry a Vite
// content hash, so their bytes never change for a given URL and browsers may
// cache them forever. Everything else — above all index.html, which references
// the current bundle names — must be revalidated on every use so a stale shell
// never requests bundles the running binary no longer embeds.
const (
	assetCacheControl = "public, max-age=31536000, immutable"
	shellCacheControl = "no-cache"
)

type gzippedStaticFile struct {
	body        []byte
	contentType string
}

// gzipStaticFiles compresses the embedded text assets once when the UI server
// is constructed. The uncompressed bytes remain the fallback identity
// representation; the gzip copy is served only to clients that negotiate it.
func gzipStaticFiles(content fs.FS) map[string]gzippedStaticFile {
	compressed := make(map[string]gzippedStaticFile)
	_ = fs.WalkDir(content, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !compressibleStaticFile(name) {
			return nil
		}
		contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		if contentType == "" {
			return nil
		}
		raw, err := fs.ReadFile(content, name)
		if err != nil {
			return nil
		}
		var buf bytes.Buffer
		writer, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err != nil {
			return nil
		}
		if _, err := writer.Write(raw); err != nil {
			_ = writer.Close()
			return nil
		}
		if err := writer.Close(); err != nil {
			return nil
		}
		if buf.Len() < len(raw) {
			compressed[name] = gzippedStaticFile{body: buf.Bytes(), contentType: contentType}
		}
		return nil
	})
	return compressed
}

func compressibleStaticFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".js", ".css", ".svg", ".txt", ".json", ".webmanifest", ".map":
		return true
	}
	return false
}

// acceptsGzip parses the subset of Accept-Encoding needed here: wildcard or
// explicit gzip, with q=0 meaning refused. Invalid entries are ignored rather
// than guessed.
func acceptsGzip(header string) bool {
	gzipSeen, gzipAccepted, wildcardAccepted := false, false, false
	for _, item := range strings.Split(header, ",") {
		parts := strings.Split(item, ";")
		coding := strings.ToLower(strings.TrimSpace(parts[0]))
		if coding == "" {
			continue
		}
		quality := 1.0
		valid := true
		for _, parameter := range parts[1:] {
			key, value, ok := strings.Cut(strings.TrimSpace(parameter), "=")
			if !ok {
				if strings.EqualFold(strings.TrimSpace(parameter), "q") {
					valid = false
					break
				}
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(key), "q") {
				continue
			}
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil || parsed < 0 || parsed > 1 {
				valid = false
				break
			}
			quality = parsed
		}
		if !valid {
			continue
		}
		switch coding {
		case "gzip":
			gzipSeen, gzipAccepted = true, quality > 0
		case "*":
			wildcardAccepted = quality > 0
		}
	}
	if gzipSeen {
		return gzipAccepted
	}
	return wildcardAccepted
}

func staticHandler() http.Handler {
	content, err := fs.Sub(staticFiles, "static")
	if err != nil {
		// Never panic in library-adjacent code: serve a plain 500 instead.
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "static assets unavailable", http.StatusInternalServerError)
		})
	}
	files := http.FileServer(http.FS(content))
	compressed := gzipStaticFiles(content)
	serve := func(w http.ResponseWriter, r *http.Request, name string) {
		gzipped, ok := compressed[name]
		if ok {
			w.Header().Add("Vary", "Accept-Encoding")
			if acceptsGzip(strings.Join(r.Header.Values("Accept-Encoding"), ",")) {
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Type", gzipped.contentType)
				// ServeContent deliberately skips Content-Length whenever the
				// caller set Content-Encoding (to tolerate streaming gzip
				// wrappers). These bytes are already fully compressed and
				// seekable, so the length is exact; range responses overwrite it.
				w.Header().Set("Content-Length", strconv.Itoa(len(gzipped.body)))
				http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(gzipped.body))
				return
			}
		}
		files.ServeHTTP(w, r)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// StaticGuard already applied its baseline security headers; replace
		// the CSP before anything is written (headers stay mutable until the
		// first write).
		w.Header().Set("Content-Security-Policy", staticCSP)
		if r.URL.Path == "/" {
			w.Header().Set("Cache-Control", shellCacheControl)
			serve(w, r, "index.html")
			return
		}
		name := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(r.URL.Path)), "/")
		info, err := fs.Stat(content, name)
		if err != nil {
			// A miss for a file-like path (hashed bundle, font, image) must
			// 404 instead of falling back to the app shell: serving
			// index.html under a .js URL hides broken bundle references
			// behind a 200 text/html that browsers then cache.
			if assetLike(name) {
				http.NotFound(w, r)
				return
			}
			// Extension-less misses are client-side navigations; they get
			// the shell.
			clone := r.Clone(r.Context())
			clone.URL.Path = "/"
			w.Header().Set("Cache-Control", shellCacheControl)
			serve(w, clone, "index.html")
			return
		}
		if strings.HasPrefix(name, "assets/") && !info.IsDir() {
			w.Header().Set("Cache-Control", assetCacheControl)
		} else {
			w.Header().Set("Cache-Control", shellCacheControl)
		}
		if r.URL.Path == "/index.html" {
			// FileServer canonicalizes /index.html to /. Keep that redirect;
			// compressing the body here would turn the canonicalization into
			// a duplicate second copy of the shell.
			files.ServeHTTP(w, r)
			return
		}
		serve(w, r, name)
	})
}

// assetLike reports whether a static-handler miss path refers to a concrete
// file rather than a client-side route. Paths under /assets/ always do; at
// the root the file's extension decides, so llms.txt and bluntcode-mark.svg
// (which exist in the embed FS and never reach the fallback) keep working
// while a missing favicon.ico or stale bundle 404s.
func assetLike(name string) bool {
	if strings.HasPrefix(name, "assets/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".js", ".css", ".map", ".svg", ".png", ".jpg", ".jpeg", ".gif",
		".webp", ".ico", ".woff", ".woff2", ".txt", ".json", ".webmanifest":
		return true
	}
	return false
}

// boundPort extracts the loopback port from a bound listener, or 0 when the
// address is not a TCP address.
func boundPort(listener net.Listener) int {
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0
	}
	return addr.Port
}

// serverPortPath locates the hint file where a running server records the
// port it bound, so a later launch can find the existing instance.
func serverPortPath() (string, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return "", err
	}
	return filepath.Join(paths.DataDir, "server.port"), nil
}

func writeServerPort(port int) {
	path, err := serverPortPath()
	if err != nil {
		return
	}
	_ = os.WriteFile(path, []byte(fmt.Sprintf("%d", port)), 0o600)
}

func removeServerPort() {
	path, err := serverPortPath()
	if err != nil {
		return
	}
	_ = os.Remove(path)
}

// serverTokenPath locates the file holding the running server's API token.
func serverTokenPath() (string, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return "", err
	}
	return filepath.Join(paths.DataDir, "server.token"), nil
}

func writeServerToken(token string) error {
	path, err := serverTokenPath()
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(token), 0o600)
}

func readServerToken() string {
	path, err := serverTokenPath()
	if err != nil {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func removeServerToken() {
	path, err := serverTokenPath()
	if err != nil {
		return
	}
	_ = os.Remove(path)
}

// signInURL is the UI address carrying the token in the fragment, which the
// browser keeps out of requests, server logs, and Referer headers; the UI
// stores it in origin-scoped localStorage and strips it from the URL.
func signInURL(base, token string) string {
	if token == "" {
		return base
	}
	return base + "#" + api.TokenFragmentKey + "=" + token
}

// Only server mode needs a sign-in link. Desktop navigation receives it directly.
func printServerURL(prefix, url, token string) {
	fmt.Println(prefix + url)
	if token != "" {
		fmt.Println("Sign in: " + signInURL(url, token))
	}
}

// handoffToPort probes a loopback port for a live Blunt Code server and, when
// found, reveals the desktop window instead of starting a second instance. The
// probe authenticates with the token the running server wrote and verifies
// the meta payload's api_version, so a foreign 200-on-that-path can never
// capture the handoff. It reports whether the handoff happened; anything
// else (foreign owner, dead port, stale hint) leaves the caller to proceed
// normally.
func handoffToPort(port int, noBrowser, detached bool) bool {
	if port <= 0 {
		return false
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	token := readServerToken()
	request, err := http.NewRequest(http.MethodGet, url+"api/v1/meta", nil)
	if err != nil {
		return false
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	var meta struct {
		APIVersion string `json:"api_version"`
		Version    string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&meta); err != nil {
		return false
	}
	if meta.APIVersion != api.APIVersion || meta.Version == "" {
		return false
	}
	if noBrowser || !desktopSupported {
		printServerURL("Blunt Code already running on ", url, token)
	} else if !focusDesktop(port) {
		if err := runDesktop(signInURL(url+"workspaces", token), port, nil); err != nil {
			if detached {
				desktopError(err)
			}
			fatal(err)
		}
	}
	return true
}

// handoffToRunning hands off to the instance holding the single-instance lock
// by probing its recorded port hint.
func handoffToRunning(noBrowser, detached bool) bool {
	path, err := serverPortPath()
	if err != nil {
		return false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var port int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &port); err != nil {
		return false
	}
	return handoffToPort(port, noBrowser, detached)
}
func fatal(err error) { fmt.Fprintln(os.Stderr, "bluntcode:", err); os.Exit(1) }

// printHelp writes the one-line usage of every subcommand. It goes to stdout
// so `bluntcode help` is pipeline-friendly, unlike the per-command usage
// errors which stay on stderr.
func printHelp(w io.Writer) {
	fmt.Fprintln(w, "Blunt Code "+version+" - local code quality and security analysis for Windows")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  bluntcode [path] [--no-browser] [--port N]   start Blunt Code (desktop on Windows)")
	fmt.Fprintln(w, "  "+scanUsage)
	fmt.Fprintln(w, "  "+hookInstallUsage)
	fmt.Fprintln(w, "  "+pruneUsage)
	fmt.Fprintln(w, "  "+doctorUsage)
	fmt.Fprintln(w, "  "+configUsage)
	fmt.Fprintln(w, "  "+workspaceUsage)
	fmt.Fprintln(w, "  bluntcode findings <search|list|preview> [args]")
	fmt.Fprintln(w, "  bluntcode history [path] | bluntcode history compare <id1> <id2>")
	fmt.Fprintln(w, "  "+reportUsage)
	fmt.Fprintln(w, "  bluntcode suppress <list|add|remove|import> <workspace> [args]")
	fmt.Fprintln(w, "  bluntcode rules <list|disable|enable|overrides> <workspace> [args]")
	fmt.Fprintln(w, "  bluntcode tools <list|install|uninstall|repair|update> [tool-id]")
	fmt.Fprintln(w, "  bluntcode pentest probe <url> [--auth-mode ...] [--scope ...]")
	fmt.Fprintln(w, "  bluntcode stats [path] | bluntcode trends <path> | bluntcode risk <path>")
	fmt.Fprintln(w, "  bluntcode update check [--json]")
	fmt.Fprintln(w, "  bluntcode clean [--logs] [--cache] [--vacuum] [--all] [--json]")
	fmt.Fprintln(w, "  bluntcode auth <login|status|logout> [arguments]")
	fmt.Fprintln(w, "  bluntcode pr list [path] [--mine|--review] | bluntcode pr scan <number|url> [path]")
	fmt.Fprintln(w, "  bluntcode cli [command]   built-in reference manual and guides")
	fmt.Fprintln(w, "  "+mcpUsage+"   local agent issue queue over stdio")
	fmt.Fprintln(w, "  "+agentUsage+"   agent helper (docs + scan with --json --quiet)")
	fmt.Fprintln(w, "  "+llmUsage)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run `bluntcode <command> --help` or `bluntcode cli <command>` for command details.")
	fmt.Fprintln(w, "Web UI documentation is available at /cli when the server is running.")
}
