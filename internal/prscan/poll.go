package prscan

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bluntcode/internal/auth"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/forge"
)

// PollTarget is one open pull request the auto-poller should scan.
type PollTarget struct {
	Number  int
	Key     string
	HeadSHA string
}

// RetryAfterError carries the forge's Retry-After delay so the poller can
// wait at least that long before polling the workspace again.
type RetryAfterError struct {
	Err   error
	After time.Duration
}

func (e *RetryAfterError) Error() string { return e.Err.Error() }
func (e *RetryAfterError) Unwrap() error { return e.Err }

// PollTargets lists the workspace's open PRs and returns those to scan: a
// PR whose newest pinned scan saw a different head (forge.SHAMatches, so
// 12-character Bitbucket heads compare by prefix) or a different base tip
// (BranchTip, once per distinct base). A PR whose newest scan pinned
// nothing (never scanned, or it failed before pinning) is returned unless
// tried(key, head) says the poller already queued it at this head, so a
// failing PR is retried only when its head moves or the app restarts. PRs
// with a queued or running scan are skipped. It never comments.
func (s *Service) PollTargets(ctx context.Context, work core.Workspace, tried func(key, head string) bool) ([]PollTarget, error) {
	if s.resolver == nil || s.latestScan == nil {
		return nil, fmt.Errorf("PR scan service is not configured")
	}
	if s.offline != nil && s.offline(ctx) {
		return nil, ErrOffline
	}
	repo, err := s.workspaceRepo(ctx, work)
	if err != nil {
		return nil, err
	}
	resolution, err := s.resolver.ResolveForRepository(ctx, repo.Host, repo)
	if err != nil {
		return nil, err
	}
	credential := resolution.Credential
	client, err := s.newForge(credential)
	if err != nil {
		return nil, pollError(err, credential)
	}
	prs, _, err := client.ListOpenPRs(ctx, repo)
	if err != nil {
		return nil, pollError(err, credential)
	}
	keys := make([]string, len(prs))
	for i, pr := range prs {
		keys[i] = ScanKey(repo, pr.Number)
	}
	latest, err := s.latestScan(ctx, work.ID, keys)
	if err != nil {
		return nil, fmt.Errorf("load pull request scans: %w", err)
	}
	tips := map[string]string{}
	var out []PollTarget
	for i, pr := range prs {
		scan, ok := latest[keys[i]]
		switch {
		case ok && !database.IsTerminalScanState(scan.State):
			continue
		case !ok || scan.PRMeta == nil:
			if tried(keys[i], pr.HeadSHA) {
				continue
			}
		case forge.SHAMatches(scan.PRMeta.HeadSHA, pr.HeadSHA):
			tip, seen := tips[pr.BaseBranch]
			if !seen {
				tip, err = client.BranchTip(ctx, repo, pr.BaseBranch)
				// A base branch that is gone cannot prove a change; any
				// other failure (rate limit, outage) backs the poll off.
				if err != nil && !errors.Is(err, forge.ErrNotFound) {
					return nil, pollError(err, credential)
				}
				tips[pr.BaseBranch] = tip
			}
			if tip == "" || forge.SHAMatches(scan.PRMeta.BaseTipSHA, tip) {
				continue
			}
		}
		out = append(out, PollTarget{Number: pr.Number, Key: keys[i], HeadSHA: pr.HeadSHA})
	}
	return out, nil
}

func pollError(err error, credential auth.Credential) error {
	scrubbed := forgeError(err, credential)
	var forgeErr *forge.Error
	if errors.As(err, &forgeErr) && forgeErr.RetryAfter > 0 {
		return &RetryAfterError{Err: scrubbed, After: forgeErr.RetryAfter}
	}
	return scrubbed
}
