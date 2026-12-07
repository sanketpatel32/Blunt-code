package prscan

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/auth"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/forge"
	"bluntcode/internal/gitx"
	"bluntcode/internal/process"
	"bluntcode/internal/repoconfig"
	"bluntcode/internal/scans"
)

var (
	ErrInvalidInput    = errors.New("invalid pull request scan input")
	ErrMismatchedRepo  = errors.New("pull request does not belong to the workspace repository")
	ErrPentestRejected = errors.New("pentest is refused for PR scans")
)

type CredentialResolver interface {
	ResolveForRepository(ctx context.Context, host forge.Host, repo forge.RepoRef) (auth.Resolution, error)
}

type forgeFactory func(auth.Credential) (forge.Forge, error)

// Service validates PR scan requests and owns the one D3 Prepare callback.
// Forge and git fetch operations happen only inside the scan queue slot.
type Service struct {
	store      *Store
	resolver   CredentialResolver
	newForge   forgeFactory
	readOrigin func(context.Context, string) (string, error)
	checkRef   func(context.Context, string) error
	offline    func(context.Context) bool
	latestScan ScanLookup
	// db and commentLocks back summary comments (P7); commentLocks
	// serializes posts per pull request.
	db           *database.DB
	commentLocks sync.Map
}

// ScanLookup returns the newest PR scan per diff key (see ScanKey) in one
// workspace. Keys with no scan are simply absent from the map.
type ScanLookup func(ctx context.Context, workspaceID string, keys []string) (map[string]core.Scan, error)

// SetScanLookup lets ListOpen attach each PR's latest scan verdict. Without
// it (the headless CLI) the list carries no scan state.
func (s *Service) SetScanLookup(fn ScanLookup) { s.latestScan = fn }

// ScanKey is the diff key every scan of one pull request shares.
func ScanKey(repo forge.RepoRef, number int) string {
	return strings.ToLower(string(repo.Host)+"/"+repo.Owner+"/"+repo.Repo) + "#" + strconv.Itoa(number)
}

// Repository returns "<host>/<owner>/<repo>" when the workspace's origin
// parses as a supported forge remote. It reads local git config only.
func (s *Service) Repository(ctx context.Context, work core.Workspace) (string, error) {
	if !work.GitRepository {
		return "", fmt.Errorf("%w: workspace is not a git repository", ErrInvalidInput)
	}
	repo, err := s.workspaceRepo(ctx, work)
	if err != nil {
		return "", err
	}
	return string(repo.Host) + "/" + repo.Owner + "/" + repo.Repo, nil
}

func NewService(store *Store, resolver CredentialResolver) *Service {
	// One in-memory ETag cache per service: GitHub list pages are keyed by
	// credential and URL inside it, so repeated inbox loads and auto-poll
	// ticks revalidate instead of spending rate limit on unchanged lists.
	etags := forge.NewETagCache()
	return &Service{
		store:    store,
		resolver: resolver,
		newForge: func(credential auth.Credential) (forge.Forge, error) {
			return auth.NewCachedForgeClient(credential, nil, etags)
		},
		readOrigin: readOriginURL,
		checkRef:   checkBranchName,
	}
}

func (s *Service) Store() *Store { return s.store }

// SetOfflineChecker lets the API re-check the user's offline setting inside
// the queue slot; enabling offline after acceptance must still prevent forge
// and fetch network activity.
func (s *Service) SetOfflineChecker(fn func(context.Context) bool) { s.offline = fn }

// BuildRequest validates the synchronous trust boundary and returns the lazy
// D3 diff request. Queue capacity is accepted before forge I/O starts.
func (s *Service) BuildRequest(ctx context.Context, work core.Workspace, prInput, profile string) (scans.DiffRequest, error) {
	if strings.TrimSpace(prInput) == "" {
		return scans.DiffRequest{}, fmt.Errorf("%w: pr is required", ErrInvalidInput)
	}
	if !work.GitRepository {
		return scans.DiffRequest{}, fmt.Errorf("%w: workspace is not a git repository", ErrInvalidInput)
	}
	if profile != "" {
		parsed, err := analyzers.ParseProfile(profile)
		if err != nil {
			return scans.DiffRequest{}, fmt.Errorf("%w: %s", ErrInvalidInput, err)
		}
		if parsed == analyzers.ProfilePentest {
			return scans.DiffRequest{}, ErrPentestRejected
		}
		profile = parsed
	}
	workspaceRepo, err := s.workspaceRepo(ctx, work)
	if err != nil {
		return scans.DiffRequest{}, err
	}
	repo := workspaceRepo
	number := 0
	if numericPR(prInput) {
		number, err = strconv.Atoi(strings.TrimSpace(prInput))
		if err != nil || number <= 0 {
			return scans.DiffRequest{}, fmt.Errorf("%w: pull request number is invalid", ErrInvalidInput)
		}
	} else {
		var urlRepo forge.RepoRef
		urlRepo, number, err = forge.ParsePRURL(prInput)
		if err != nil {
			return scans.DiffRequest{}, fmt.Errorf("%w: %s", ErrInvalidInput, err)
		}
		if !sameRepo(workspaceRepo, urlRepo) {
			return scans.DiffRequest{}, ErrMismatchedRepo
		}
		repo = urlRepo
	}
	key := ScanKey(repo, number)
	return scans.DiffRequest{
		DiffSource:   "pr",
		DiffKey:      key,
		UseMergeBase: true,
		Untrusted:    true,
		Profile:      profile,
		Prepare: func(prepareCtx context.Context, scanID string, req *scans.DiffRequest) error {
			return s.prepare(prepareCtx, scanID, work, repo, number, profile, req)
		},
	}, nil
}

func (s *Service) workspaceRepo(ctx context.Context, work core.Workspace) (forge.RepoRef, error) {
	origin, err := s.readOrigin(ctx, work.RootPath)
	if err != nil {
		return forge.RepoRef{}, fmt.Errorf("%w: workspace has no readable origin remote", ErrInvalidInput)
	}
	repo, err := forge.ParseRemote(origin)
	if err != nil {
		return forge.RepoRef{}, fmt.Errorf("%w: workspace origin is not a supported GitHub or Bitbucket repository", ErrInvalidInput)
	}
	return repo, nil
}

// List filters accepted by ListOpen. Both need the credential's identity.
const (
	FilterMine   = "mine"
	FilterReview = "review"
)

// ErrOffline is returned before any forge call when offline mode is on.
var ErrOffline = errors.New("offline mode is enabled; turn it off in Settings to reach GitHub or Bitbucket")

// ListedPR is the inbox/CLI view of one open pull request.
type ListedPR struct {
	Number             int       `json:"number"`
	Title              string    `json:"title"`
	Author             string    `json:"author"`
	URL                string    `json:"url"`
	UpdatedAt          time.Time `json:"updated_at"`
	BaseBranch         string    `json:"base_branch"`
	HeadBranch         string    `json:"head_branch"`
	HeadSHA            string    `json:"head_sha"`
	FromFork           bool      `json:"from_fork"`
	RequestedReviewers []string  `json:"requested_reviewers"`
	// Scan is the PR's newest scan in this workspace, when one exists.
	Scan *ListedScan `json:"scan,omitempty"`
}

// Stale reasons. A finished verdict is stale when the PR head moved, the
// base branch tip moved, or freshness could not be proven (no pinned SHAs,
// or the base tip could not be read).
const (
	StaleHeadMoved  = "head_moved"
	StaleBaseMoved  = "base_moved"
	StaleUnverified = "unverified"
)

// ListedScan is the inbox view of a PR's newest scan. Verdict is set only
// once the scan finished, and Stale applies only to finished scans.
type ListedScan struct {
	ID          string     `json:"id"`
	State       string     `json:"state"`
	Verdict     string     `json:"verdict,omitempty"`
	Profile     string     `json:"profile,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	Stale       bool       `json:"stale"`
	StaleReason string     `json:"stale_reason,omitempty"`
}

type PRList struct {
	Repository string     `json:"repository"`
	Items      []ListedPR `json:"items"`
	// Omitted counts open PRs the forge returned but that could not be read
	// (for example a deleted-fork source). They are left out of Items and,
	// since their metadata is unusable, are not matched against filters.
	Omitted int `json:"omitted"`
	// IdentityAvailable says the credential exposes an account ID, so the
	// mine and review filters can work.
	IdentityAvailable bool `json:"identity_available"`
}

// ListOpen lists the open pull requests of the workspace's origin repository.
// "mine" keeps PRs the credential's user authored; "review" keeps PRs that
// request the user's review. Both fail with forge.ErrNoIdentity when the
// credential exposes no user (anonymous access, Bitbucket access tokens) or
// no immutable account ID: matching on user-settable names would let anyone
// make their PR appear under another user's filter.
func (s *Service) ListOpen(ctx context.Context, work core.Workspace, filter string) (PRList, error) {
	if filter != "" && filter != FilterMine && filter != FilterReview {
		return PRList{}, fmt.Errorf("%w: filter must be mine or review", ErrInvalidInput)
	}
	if s.resolver == nil {
		return PRList{}, fmt.Errorf("PR scan service is not configured")
	}
	if s.offline != nil && s.offline(ctx) {
		return PRList{}, ErrOffline
	}
	repo, err := s.workspaceRepo(ctx, work)
	if err != nil {
		return PRList{}, err
	}
	resolution, err := s.resolver.ResolveForRepository(ctx, repo.Host, repo)
	if err != nil {
		return PRList{}, err
	}
	credential := resolution.Credential
	client, err := s.newForge(credential)
	if err != nil {
		return PRList{}, forgeError(err, credential)
	}
	prs, omitted, err := client.ListOpenPRs(ctx, repo)
	if err != nil {
		return PRList{}, forgeError(err, credential)
	}
	userID := ""
	if filter != "" {
		identity, err := client.Identity(ctx)
		if err != nil {
			return PRList{}, forgeError(err, credential)
		}
		if identity.ID == "" {
			return PRList{}, &sentinelError{message: "the credential's identity has no account ID to match pull requests against", sentinel: forge.ErrNoIdentity}
		}
		userID = identity.ID
	} else if credential.Kind != auth.KindAnonymous {
		// Probe only: an unfiltered list never fails because the
		// credential has no identity; the filters are just unavailable.
		if identity, err := client.Identity(ctx); err == nil {
			userID = identity.ID
		}
	}
	list := PRList{Repository: string(repo.Host) + "/" + repo.Owner + "/" + repo.Repo, Items: []ListedPR{}, Omitted: omitted, IdentityAvailable: userID != ""}
	for _, pr := range prs {
		if filter == FilterMine && pr.AuthorID != userID {
			continue
		}
		if filter == FilterReview && !slices.Contains(pr.RequestedReviewerIDs, userID) {
			continue
		}
		reviewers := pr.RequestedReviewers
		if reviewers == nil {
			reviewers = []string{}
		}
		list.Items = append(list.Items, ListedPR{
			Number: pr.Number, Title: pr.Title, Author: pr.Author, URL: pr.URL, UpdatedAt: pr.UpdatedAt,
			BaseBranch: pr.BaseBranch, HeadBranch: pr.HeadBranch, HeadSHA: pr.HeadSHA, FromFork: pr.FromFork,
			RequestedReviewers: reviewers,
		})
	}
	if err := s.attachScans(ctx, client, repo, work, list.Items); err != nil {
		return PRList{}, err
	}
	return list, nil
}

// attachScans adds each PR's newest scan and marks finished verdicts stale
// when !SHAMatches(scan head, PR head) or the live base tip differs from the
// scan's base tip. BranchTip runs once per distinct base branch, and only
// for PRs whose head still matches.
func (s *Service) attachScans(ctx context.Context, client forge.Forge, repo forge.RepoRef, work core.Workspace, items []ListedPR) error {
	if s.latestScan == nil || len(items) == 0 {
		return nil
	}
	keys := make([]string, len(items))
	for i, item := range items {
		keys[i] = ScanKey(repo, item.Number)
	}
	latest, err := s.latestScan(ctx, work.ID, keys)
	if err != nil {
		return fmt.Errorf("load pull request scans: %w", err)
	}
	// An empty tip records a failed BranchTip, so a failing base branch is
	// asked once too.
	tips := map[string]string{}
	for i := range items {
		scan, ok := latest[keys[i]]
		if !ok {
			continue
		}
		view := &ListedScan{ID: scan.ID, State: scan.State, Profile: scan.Profile, FinishedAt: scan.FinishedAt}
		items[i].Scan = view
		if scan.State != "completed" && scan.State != "completed_with_warnings" {
			continue
		}
		view.Verdict = scan.DiffVerdict
		if scan.PRMeta == nil {
			view.StaleReason = StaleUnverified
		} else if !forge.SHAMatches(scan.PRMeta.HeadSHA, items[i].HeadSHA) {
			view.StaleReason = StaleHeadMoved
		} else {
			base := items[i].BaseBranch
			current, seen := tips[base]
			if !seen {
				if sha, err := client.BranchTip(ctx, repo, base); err == nil {
					current = sha
				}
				tips[base] = current
			}
			switch {
			case current == "":
				view.StaleReason = StaleUnverified
			case !forge.SHAMatches(scan.PRMeta.BaseTipSHA, current):
				view.StaleReason = StaleBaseMoved
			}
		}
		view.Stale = view.StaleReason != ""
	}
	return nil
}

// forgeError scrubs credential material while keeping the forge sentinel
// callers map to status codes, and says when the request ran anonymously.
func forgeError(err error, credential auth.Credential) error {
	scrubbed := scrubCredentialError(err, credential).Error()
	for _, sentinel := range []error{forge.ErrAuth, forge.ErrNotFound, forge.ErrNoIdentity} {
		if !errors.Is(err, sentinel) {
			continue
		}
		if credential.Kind == auth.KindAnonymous {
			name, _, _ := strings.Cut(string(credential.Host), ".")
			scrubbed += " (no " + string(credential.Host) + " credential was found; run `bluntcode auth login " + name + "`)"
		}
		return &sentinelError{message: scrubbed, sentinel: sentinel}
	}
	return errors.New(scrubbed)
}

type sentinelError struct {
	message  string
	sentinel error
}

func (e *sentinelError) Error() string { return e.message }
func (e *sentinelError) Unwrap() error { return e.sentinel }

func numericPR(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func sameRepo(a, b forge.RepoRef) bool {
	return a.Host == b.Host && strings.EqualFold(a.Owner, b.Owner) && strings.EqualFold(a.Repo, b.Repo)
}

func readOriginURL(ctx context.Context, root string) (string, error) {
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result, err := process.Run(timeout, process.Request{
		Command: "git",
		Args:    []string{"-C", root, "config", "--get", "remote.origin.url"},
		Env:     []string{"GIT_TERMINAL_PROMPT=0"},
	})
	if err != nil || result.ExitCode != 0 || result.Truncated {
		return "", fmt.Errorf("read origin remote")
	}
	return strings.TrimSpace(string(result.Stdout)), nil
}

func checkBranchName(ctx context.Context, branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return fmt.Errorf("branch name is unsafe")
	}
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result, err := process.Run(timeout, process.Request{
		Command: "git",
		Args:    []string{"check-ref-format", "--branch", branch},
		Env:     []string{"GIT_TERMINAL_PROMPT=0"},
	})
	if err != nil || result.ExitCode != 0 || result.Truncated {
		return fmt.Errorf("branch name failed git check-ref-format")
	}
	return nil
}

func (s *Service) prepare(ctx context.Context, scanID string, work core.Workspace, repo forge.RepoRef, number int, requestedProfile string, req *scans.DiffRequest) error {
	if s.resolver == nil || s.store == nil {
		return fmt.Errorf("PR scan service is not configured")
	}
	if s.offline != nil && s.offline(ctx) {
		return fmt.Errorf("offline mode is enabled; pull request scans require forge access")
	}
	resolution, err := s.resolver.ResolveForRepository(ctx, repo.Host, repo)
	if err != nil {
		return err
	}
	credential := resolution.Credential
	client, err := s.newForge(credential)
	if err != nil {
		return scrubCredentialError(err, credential)
	}
	pr, err := client.GetPR(ctx, repo, number)
	if err != nil {
		return scrubCredentialError(err, credential)
	}
	if err := s.validatePRBranches(ctx, pr); err != nil {
		return err
	}

	var storePath, headRef, baseRef, headSHA, baseSHA string
	matched := false
	for attempt := 0; attempt < 2 && !matched; attempt++ {
		if attempt == 1 {
			pr, err = client.GetPR(ctx, repo, number)
			if err != nil {
				return scrubCredentialError(err, credential)
			}
			if err := s.validatePRBranches(ctx, pr); err != nil {
				return err
			}
		}
		storePath, headRef, baseRef, err = s.store.FetchPRRefs(ctx, repo, pr, scanID, credential)
		if err != nil {
			return err
		}
		headSHA, err = pinnedSHA(ctx, storePath, headRef)
		if err != nil {
			_ = s.store.DeleteRefsForRepo(context.Background(), repo, scanID)
			return err
		}
		baseSHA, err = pinnedSHA(ctx, storePath, baseRef)
		if err != nil {
			_ = s.store.DeleteRefsForRepo(context.Background(), repo, scanID)
			return err
		}
		matched = forge.SHAMatches(headSHA, pr.HeadSHA)
	}
	if !matched {
		_ = s.store.DeleteRefsForRepo(context.Background(), repo, scanID)
		return fmt.Errorf("fetched pull request head does not match the host-reported head after one retry")
	}
	if ctx.Err() != nil {
		_ = s.store.DeleteRefsForRepo(context.Background(), repo, scanID)
		return ctx.Err()
	}

	mergeBaseSHA, err := gitx.MergeBase(ctx, storePath, baseRef, headRef)
	if err != nil {
		_ = s.store.DeleteRefsForRepo(context.Background(), repo, scanID)
		return fmt.Errorf("compute pull request merge-base: %w", err)
	}
	mergeBaseSHA, err = validPinnedSHA(mergeBaseSHA)
	if err != nil {
		_ = s.store.DeleteRefsForRepo(context.Background(), repo, scanID)
		return err
	}
	baseInput, err := repoconfig.ReadBase(ctx, storePath, mergeBaseSHA)
	if err != nil {
		_ = s.store.DeleteRefsForRepo(context.Background(), repo, scanID)
		return fmt.Errorf("read pinned base configuration: %w", err)
	}
	overrides := repoconfig.ScanOverrides{}
	if requestedProfile != "" {
		overrides.Profile, overrides.ProfileSet = requestedProfile, true
	}
	settings, err := repoconfig.ResolvePRScan(baseInput.Config, overrides, repoconfig.WorkspaceSettings{Profile: work.DefaultProfile})
	if err != nil {
		_ = s.store.DeleteRefsForRepo(context.Background(), repo, scanID)
		return err
	}
	if req.Repo == "" {
		req.Repo = storePath
	}
	if req.Base == "" {
		req.Base = baseRef
	}
	if req.Head == "" {
		req.Head = headRef
	}
	if req.IgnoreRules == nil {
		req.IgnoreRules = append([]string(nil), baseInput.IgnoreRules...)
	}
	if req.Profile == "" {
		req.Profile = settings.Profile
	}
	if req.Gate.FailOn.Empty() && req.Gate.MaxFindings == 0 {
		req.Gate = settings.Gate
	}
	prURL := pr.URL
	if prURL == "" {
		prURL = canonicalPRURL(repo, number)
	}
	req.PRMeta = &core.PRScanMeta{
		Host:       string(repo.Host),
		Repo:       repo.Owner + "/" + repo.Repo,
		Number:     number,
		URL:        prURL,
		HeadSHA:    headSHA,
		BaseTipSHA: baseSHA,
	}
	return nil
}

func (s *Service) validatePRBranches(ctx context.Context, pr forge.PR) error {
	if err := s.checkRef(ctx, pr.BaseBranch); err != nil {
		return fmt.Errorf("base branch is invalid: %w", err)
	}
	if err := s.checkRef(ctx, pr.HeadBranch); err != nil {
		return fmt.Errorf("head branch is invalid: %w", err)
	}
	return nil
}

func pinnedSHA(ctx context.Context, repo, ref string) (string, error) {
	sha, err := gitx.RevParse(ctx, repo, ref)
	if err != nil {
		return "", err
	}
	return validPinnedSHA(sha)
}

func validPinnedSHA(sha string) (string, error) {
	if len(sha) != 40 {
		return "", fmt.Errorf("pinned PR ref did not resolve to a 40-character SHA")
	}
	for _, r := range sha {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return "", fmt.Errorf("pinned PR ref did not resolve to a hexadecimal SHA")
		}
	}
	return strings.ToLower(sha), nil
}

func canonicalPRURL(repo forge.RepoRef, number int) string {
	if repo.Host == forge.HostGitHub {
		return "https://github.com/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Repo) + "/pull/" + strconv.Itoa(number)
	}
	return "https://bitbucket.org/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Repo) + "/pull-requests/" + strconv.Itoa(number)
}
