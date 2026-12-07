package main

// `bluntcode pr list|scan` lists a workspace's open pull requests and runs a
// PR diff scan through the P4 machinery: the PR is fetched into the
// app-owned store (never the user's repo), scanned untrusted, and classified
// against its merge-base. While the app is open both commands go through its
// loopback API; otherwise they run locally. Exit codes match `bluntcode scan`.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"unicode/utf8"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/auth"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/forge"
	"bluntcode/internal/instance"
	"bluntcode/internal/prscan"
	"bluntcode/internal/scans"
	"bluntcode/internal/workspace"
)

const (
	prUsage     = "usage: bluntcode pr <list|scan> [arguments]"
	prListUsage = "usage: bluntcode pr list [path] [--mine|--review] [--json]"
	prScanUsage = "usage: bluntcode pr scan <number|url> [path] [--profile quick|standard|deep] [--fail-on high+] [--format text|json|github|sarif|csv|jsonl|markdown] [--comment-preview | --post [--preview-sha <hash>] [--confirm-new]]"
)

// stdinIsTerminal and prCommentInput are seams for the plain --post
// confirmation prompt; tests replace them.
var (
	stdinIsTerminal = func() bool {
		info, err := os.Stdin.Stat()
		return err == nil && info.Mode()&os.ModeCharDevice != 0
	}
	prCommentInput io.Reader = os.Stdin
)

func runPR(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprintln(stdout, prListUsage)
		fmt.Fprintln(stdout, prScanUsage)
		return 0
	}
	switch args[0] {
	case "list", "ls":
		return runPRList(args[1:], stdout, stderr)
	case "scan":
		return runPRScan(args[1:], stdout, stderr, nil)
	default:
		fmt.Fprintf(stderr, "bluntcode pr: unknown subcommand %q\n", args[0])
		fmt.Fprintln(stderr, prUsage)
		return 2
	}
}

// newPRService builds the same PR service the server wires, bound to the
// local data directory and the database's live offline setting.
func newPRService(dataDir string, db *database.DB) *prscan.Service {
	service := prscan.NewService(prscan.NewStore(dataDir), auth.NewChain(auth.NewFileVault(dataDir)))
	service.SetOfflineChecker(func(ctx context.Context) bool { return offlineEnabled(ctx, db) })
	return service
}

func offlineEnabled(ctx context.Context, db *database.DB) bool {
	settings, err := db.AppSettings(ctx)
	return err == nil && settings.Offline
}

func runPRList(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("pr list", flag.ContinueOnError)
	flags.SetOutput(stderr)
	mine := flags.Bool("mine", false, "only pull requests you authored (needs a credential with a user identity)")
	review := flags.Bool("review", false, "only pull requests requesting your review (needs a credential with a user identity)")
	jsonOut := flags.Bool("json", false, "print JSON instead of a table")
	positional, err := parseFlagsInterspersed(flags, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(positional) > 1 || (*mine && *review) {
		fmt.Fprintln(stderr, "bluntcode pr list: at most one path, and --mine or --review but not both")
		fmt.Fprintln(stderr, prListUsage)
		return 2
	}
	path := "."
	if len(positional) == 1 {
		path = positional[0]
	}
	filter := ""
	if *mine {
		filter = prscan.FilterMine
	} else if *review {
		filter = prscan.FilterReview
	}
	root, err := workspace.NormalizeRoot(path)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode pr list: %v\n", err)
		return 2
	}
	ctx := context.Background()
	var list prscan.PRList
	if client, ok := remoteClientFor(ctx); ok {
		work, err := registerRemoteWorkspace(ctx, client, root)
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode pr list: %v\n", err)
			return 3
		}
		query := ""
		if filter != "" {
			query = "?filter=" + url.QueryEscape(filter)
		}
		status, data, err := client.request(ctx, http.MethodGet, "api/v1/workspaces/"+work.ID+"/pull-requests"+query, "")
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode pr list: could not reach the running app: %v\n", err)
			return 3
		}
		if status != http.StatusOK {
			fmt.Fprintf(stderr, "bluntcode pr list: %s\n", apiErrorMessage(data, status))
			return 3
		}
		if err := json.Unmarshal(data, &list); err != nil {
			fmt.Fprintln(stderr, "bluntcode pr list: the running app returned an unreadable reply")
			return 3
		}
	} else {
		cli, release, err := openDBOnly()
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode pr list: %v\n", err)
			return 3
		}
		defer release()
		list, err = newPRService(cli.paths.DataDir, cli.db).ListOpen(ctx, core.Workspace{RootPath: root, GitRepository: true}, filter)
		if err != nil {
			if errors.Is(err, forge.ErrNoIdentity) {
				err = fmt.Errorf("the credential exposes no user identity, so --mine and --review are unavailable: %w", err)
			}
			fmt.Fprintf(stderr, "bluntcode pr list: %v\n", err)
			return 3
		}
	}
	if *jsonOut {
		if list.Items == nil {
			list.Items = []prscan.ListedPR{}
		}
		if err := writeJSONOutput(stdout, list); err != nil {
			return 3
		}
		return 0
	}
	writePRTable(stdout, list)
	return 0
}

// writePRTable renders forge-supplied text through terminalSafe: titles,
// authors and branch names are untrusted input from the PR host.
func writePRTable(w io.Writer, list prscan.PRList) {
	defer writePROmitted(w, list.Omitted)
	if len(list.Items) == 0 {
		if list.Omitted > 0 {
			fmt.Fprintf(w, "No readable open pull requests in %s.\n", terminalSafe(list.Repository))
		} else {
			fmt.Fprintf(w, "No open pull requests in %s.\n", terminalSafe(list.Repository))
		}
		return
	}
	rows := make([][]string, 0, len(list.Items))
	for _, pr := range list.Items {
		title := terminalSafe(pr.Title)
		if utf8.RuneCountInString(title) > 60 {
			title = string([]rune(title)[:59]) + "…"
		}
		branches := terminalSafe(pr.HeadBranch) + " -> " + terminalSafe(pr.BaseBranch)
		if pr.FromFork {
			branches += " (fork)"
		}
		rows = append(rows, []string{"#" + strconv.Itoa(pr.Number), title, terminalSafe(pr.Author), formatTime(pr.UpdatedAt), branches})
	}
	writeTable(w, []string{"PR", "TITLE", "AUTHOR", "UPDATED", "BRANCHES"}, rows)
}

// writePROmitted reports open PRs the forge returned but that could not be
// read (for example from a deleted fork); they are not filtered or listed.
func writePROmitted(w io.Writer, omitted int) {
	switch {
	case omitted == 1:
		fmt.Fprintln(w, "1 pull request omitted (unavailable: deleted fork or unreadable metadata).")
	case omitted > 1:
		fmt.Fprintf(w, "%d pull requests omitted (unavailable: deleted fork or unreadable metadata).\n", omitted)
	}
}

func parsePRScanFlags(args []string, errOut io.Writer) (scanConfig, error) {
	flags := flag.NewFlagSet("pr scan", flag.ContinueOnError)
	flags.SetOutput(errOut)
	profile := flags.String("profile", "", "scan profile: quick, standard, or deep (default: the PR base commit's .bluntcode.yml, then the workspace default); pentest is refused")
	failOn := flags.String("fail-on", "", "fail (exit 1) when Introduced findings reach these severities, for example high+ (default: the PR base commit's config, else high+)")
	format := flags.String("format", "", "stdout report format: text (default), json, github, sarif, csv, jsonl, or markdown")
	commentPreview := flags.Bool("comment-preview", false, "after the scan, print the summary comment and its body_sha256 without posting")
	post := flags.Bool("post", false, "after the scan, post or update the summary comment on the pull request (asks first unless --preview-sha is given)")
	previewSHA := flags.String("preview-sha", "", "with --post: post only if the body matches this body_sha256 from --comment-preview")
	confirmNew := flags.Bool("confirm-new", false, "with --post: create a new comment when an earlier post could not be confirmed")
	flags.Usage = func() {
		fmt.Fprintln(errOut, prScanUsage)
		fmt.Fprintln(errOut)
		fmt.Fprintln(errOut, "Fetches the pull request into Blunt Code's own git store (your repository")
		fmt.Fprintln(errOut, "gains no refs or objects), scans its changes untrusted against the merge-base,")
		fmt.Fprintln(errOut, "and gates on Introduced findings. Exit codes match `bluntcode scan`: 0 pass,")
		fmt.Fprintln(errOut, "1 gate tripped, 2 usage error, 3 operational failure or incomplete coverage,")
		fmt.Fprintln(errOut, "4 cancelled, 130 double Ctrl+C.")
		flags.PrintDefaults()
	}
	positional, err := parseFlagsInterspersed(flags, args)
	if err != nil {
		return scanConfig{}, err
	}
	usageError := func(message string) (scanConfig, error) {
		fmt.Fprintf(errOut, "bluntcode pr scan: %s\n", message)
		fmt.Fprintln(errOut, prScanUsage)
		return scanConfig{}, errors.New(message)
	}
	if len(positional) < 1 || len(positional) > 2 {
		return usageError("expected a pull request number or URL and at most one workspace path")
	}
	cfg := scanConfig{pr: strings.TrimSpace(positional[0]), path: ".", format: *format, timeout: scanDefaultTimeout, githubCap: 10}
	if len(positional) == 2 {
		cfg.path = positional[1]
	}
	if number, err := strconv.Atoi(cfg.pr); err == nil {
		if number <= 0 {
			return usageError("pull request number must be positive")
		}
	} else if _, _, err := forge.ParsePRURL(cfg.pr); err != nil {
		return usageError(err.Error())
	}
	if *profile != "" {
		parsed, err := analyzers.ParseProfile(*profile)
		if err != nil {
			return usageError(err.Error())
		}
		if parsed == analyzers.ProfilePentest {
			return usageError("the pentest profile is refused for pull request scans")
		}
		cfg.profile, cfg.profileSet = parsed, true
	}
	switch cfg.format {
	case "", scanFormatText, scanFormatJSON, scanFormatGitHub, scanFormatSARIF, scanFormatCSV, scanFormatJSONL, scanFormatMarkdown:
	default:
		return usageError("format must be text, json, github, sarif, csv, jsonl, or markdown")
	}
	if isFlagPassed(flags, "fail-on") {
		spec, err := scans.ParseSeveritySpec(*failOn)
		if err != nil || spec.Empty() {
			return usageError("fail-on must name severities such as high+")
		}
		cfg.gate.FailOn, cfg.failOnSet = spec, true
	}
	cfg.commentPreview, cfg.post, cfg.previewSHA, cfg.confirmNew = *commentPreview, *post, strings.ToLower(strings.TrimSpace(*previewSHA)), *confirmNew
	switch {
	case cfg.commentPreview && cfg.post:
		return usageError("use --comment-preview or --post, not both")
	case (cfg.previewSHA != "" || cfg.confirmNew) && !cfg.post:
		return usageError("--preview-sha and --confirm-new need --post")
	case cfg.previewSHA != "" && (len(cfg.previewSHA) != 64 || strings.Trim(cfg.previewSHA, "0123456789abcdef") != ""):
		return usageError("--preview-sha must be the 64-character body_sha256 printed by --comment-preview")
	case (cfg.commentPreview || cfg.post) && cfg.format != "" && cfg.format != scanFormatText:
		return usageError("--comment-preview and --post print to stdout; use them with the text format")
	case cfg.post && cfg.previewSHA == "" && !stdinIsTerminal():
		// Nothing may post unattended without a reviewed preview hash.
		return usageError("--post without --preview-sha needs an interactive terminal; run --comment-preview first, then --post --preview-sha <hash>")
	}
	return cfg, nil
}

type prCommenter func(prscan.CommentRequest) (prscan.CommentResult, error)

// runPRComment previews or posts the summary comment of a finished PR scan.
// A comment failure turns a passing or gated exit into 3; other scan exit
// codes are kept.
func runPRComment(cfg scanConfig, comment prCommenter, code int, stdout, stderr io.Writer) int {
	if !cfg.commentPreview && !cfg.post {
		return code
	}
	failed := func(err error) int {
		fmt.Fprintf(stderr, "bluntcode pr scan: summary comment: %v\n", err)
		if errors.Is(err, prscan.ErrCommentConfirmationRequired) {
			fmt.Fprintln(stderr, "Check the pull request; rerun with --post --confirm-new to create a new comment anyway.")
		}
		if code == 0 || code == 1 {
			return 3
		}
		return code
	}
	sha := cfg.previewSHA
	if sha == "" {
		preview, err := comment(prscan.CommentRequest{DryRun: true})
		if err != nil {
			return failed(err)
		}
		fmt.Fprint(stdout, preview.Body)
		fmt.Fprintf(stdout, "body_sha256: %s\n", preview.BodySHA256)
		if cfg.commentPreview {
			return code
		}
		fmt.Fprintf(stderr, "Post this comment to %s? [y/N] ", preview.PRURL)
		answer, _ := bufio.NewReader(prCommentInput).ReadString('\n')
		if answer = strings.ToLower(strings.TrimSpace(answer)); answer != "y" && answer != "yes" {
			fmt.Fprintln(stderr, "Not posted.")
			return code
		}
		sha = preview.BodySHA256
	}
	result, err := comment(prscan.CommentRequest{BodySHA256: sha, ConfirmNew: cfg.confirmNew})
	if err != nil {
		return failed(err)
	}
	fmt.Fprintf(stderr, "Summary comment %s on %s (comment %s).\n", result.Action, result.PRURL, result.CommentID)
	return code
}

// remotePRCommenter posts through the running app's API. A
// COMMENT_CONFIRMATION_REQUIRED reply keeps its sentinel for the CLI hint.
func remotePRCommenter(ctx context.Context, client *remoteClient, scanID string) prCommenter {
	return func(req prscan.CommentRequest) (prscan.CommentResult, error) {
		payload, _ := json.Marshal(map[string]any{"dry_run": req.DryRun, "body_sha256": req.BodySHA256, "confirm_new": req.ConfirmNew})
		status, data, err := client.request(ctx, http.MethodPost, "api/v1/scans/"+scanID+"/pr-comment", string(payload))
		if err != nil {
			return prscan.CommentResult{}, fmt.Errorf("could not reach the running app: %w", err)
		}
		if status != http.StatusOK {
			if apiErrorCode(data) == "COMMENT_CONFIRMATION_REQUIRED" {
				return prscan.CommentResult{}, fmt.Errorf("%w (COMMENT_CONFIRMATION_REQUIRED)", prscan.ErrCommentConfirmationRequired)
			}
			return prscan.CommentResult{}, errors.New(apiErrorMessage(data, status))
		}
		var result prscan.CommentResult
		if err := json.Unmarshal(data, &result); err != nil {
			return prscan.CommentResult{}, fmt.Errorf("the running app returned an unreadable reply")
		}
		return result, nil
	}
}

func runPRScan(args []string, stdout, stderr io.Writer, interrupts <-chan os.Signal) int {
	cfg, err := parsePRScanFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	app, release, err := openScanCore()
	if err != nil {
		if errors.Is(err, instance.ErrAlreadyRunning) {
			if code, ok := runRemotePRScan(cfg, stdout, stderr, interrupts); ok {
				return code
			}
			fmt.Fprintln(stderr, "bluntcode pr scan: another Blunt Code process is already using the data directory and did not accept the API handoff; close it and retry")
			return 3
		}
		fmt.Fprintf(stderr, "bluntcode pr scan: %v\n", err)
		return 3
	}
	defer release()
	ctx := context.Background()
	work, err := ensureWorkspace(ctx, app.db, cfg.path)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode pr scan: %v\n", err)
		return 3
	}
	if offlineEnabled(ctx, app.db) {
		fmt.Fprintf(stderr, "bluntcode pr scan: %v\n", prscan.ErrOffline)
		return 3
	}
	service := newPRService(app.paths.DataDir, app.db)
	service.SetCommentDB(app.db)
	req, err := service.BuildRequest(ctx, work, cfg.pr, cfg.profile)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode pr scan: %v\n", err)
		return 3
	}
	req.Gate.FailOn = cfg.gate.FailOn
	cfg.prRequest = &req
	if interrupts == nil {
		ch := make(chan os.Signal, 2)
		signal.Notify(ch, os.Interrupt)
		defer signal.Stop(ch)
		interrupts = ch
	}
	result := runSingleScan(app, cfg, work, scans.Baseline{}, stdout, stderr, interrupts)
	if result.scanID == "" {
		return result.code
	}
	return runPRComment(cfg, func(req prscan.CommentRequest) (prscan.CommentResult, error) {
		return service.Comment(ctx, result.scanID, req)
	}, result.code, stdout, stderr)
}

// runRemotePRScan starts the PR scan through the running app and then
// follows it exactly like a proxied `bluntcode scan`. It reports false only
// when no live app answers, so the caller can print the lock message.
func runRemotePRScan(cfg scanConfig, stdout, stderr io.Writer, interrupts <-chan os.Signal) (int, bool) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client, ok := remoteClientFor(ctx)
	if !ok {
		return 0, false
	}
	root, err := workspace.NormalizeRoot(cfg.path)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode pr scan: %v\n", err)
		return 2, true
	}
	work, err := registerRemoteWorkspace(ctx, client, root)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode pr scan: %v\n", err)
		return 3, true
	}
	body := `{"pr":` + jsonString(cfg.pr) + `,"profile":` + jsonString(cfg.profile)
	if !cfg.gate.FailOn.Empty() {
		body += `,"fail_on":` + jsonString(cfg.gate.FailOn.Label)
	}
	body += `}`
	status, data, err := client.request(ctx, http.MethodPost, "api/v1/workspaces/"+work.ID+"/pr-scans", body)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode pr scan: could not start the scan via the running app: %v\n", err)
		return 3, true
	}
	var started remoteScan
	if status != http.StatusAccepted {
		fmt.Fprintf(stderr, "bluntcode pr scan: the running app refused the scan: %s\n", apiErrorMessage(data, status))
		return 3, true
	}
	if err := json.Unmarshal(data, &started); err != nil || started.ID == "" {
		fmt.Fprintln(stderr, "bluntcode pr scan: the running app returned an unreadable scan reply")
		return 3, true
	}
	if !cfg.quiet {
		fmt.Fprintf(stderr, "bluntcode pr scan: scanning via the running app at %s\n", client.base)
	}
	result, handled := finishRemoteScan(ctx, client, cfg, work, started.ID, false, interrupts, stdout, stderr)
	if !handled || result.code == 130 || result.code == 4 || result.exitNow {
		return result.code, handled
	}
	return runPRComment(cfg, remotePRCommenter(ctx, client, started.ID), result.code, stdout, stderr), handled
}

// prVerdictExitCode applies the PR gate. The server computed the verdict with
// the --fail-on gate or the PR base commit's config, so a "block" verdict is
// the gate result; the worktree's own .bluntcode.yml never applies to a PR.
func prVerdictExitCode(code int, verdict string, stderr io.Writer) int {
	if code == 0 && verdict == "block" {
		fmt.Fprintln(stderr, "pull request gate failed: Introduced findings met the blocking rule (verdict block)")
		return 1
	}
	return code
}
