package prscan

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/auth"
	"bluntcode/internal/core"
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
}

func NewService(store *Store, resolver CredentialResolver) *Service {
	return &Service{
		store:    store,
		resolver: resolver,
		newForge: func(credential auth.Credential) (forge.Forge, error) {
			return auth.NewForgeClient(credential, nil)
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
	origin, err := s.readOrigin(ctx, work.RootPath)
	if err != nil {
		return scans.DiffRequest{}, fmt.Errorf("%w: workspace has no readable origin remote", ErrInvalidInput)
	}
	workspaceRepo, err := forge.ParseRemote(origin)
	if err != nil {
		return scans.DiffRequest{}, fmt.Errorf("%w: workspace origin is not a supported GitHub or Bitbucket repository", ErrInvalidInput)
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
	key := strings.ToLower(string(repo.Host)+"/"+repo.Owner+"/"+repo.Repo) + "#" + strconv.Itoa(number)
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
