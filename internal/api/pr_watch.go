package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/prscan"
	"bluntcode/internal/scans"
)

const (
	minPRWatchMinutes = 5
	maxPRWatchMinutes = 24 * 60
	// prWatchMaxBackoff caps the error backoff unless the forge asks for a
	// longer Retry-After.
	prWatchMaxBackoff = 6 * time.Hour
)

// prWatchScanCheck paces the wait for an auto-poll scan to finish.
// Package-level so tests can shorten it; never mutate outside tests.
var prWatchScanCheck = 2 * time.Second

// putPRWatch opts a workspace in or out of auto-poll (A1). Enabling needs an
// origin that parses as GitHub or Bitbucket; polling itself pauses while
// offline mode is on, so enabling while offline is allowed.
func (s *Server) putPRWatch(w http.ResponseWriter, r *http.Request) {
	work, ok := s.workspace(r)
	if !ok {
		fail(w, 404, "WORKSPACE_NOT_FOUND", "Workspace was not found.")
		return
	}
	var input struct {
		Enabled         *bool `json:"enabled"`
		IntervalMinutes *int  `json:"interval_minutes"`
	}
	if err := decode(r, &input); err != nil && !errors.Is(err, io.EOF) {
		fail(w, 400, "INVALID_JSON", invalidJSONMessage)
		return
	}
	if input.Enabled == nil {
		failField(w, 400, "INVALID_PR_WATCH", "enabled is required.", "enabled")
		return
	}
	if input.IntervalMinutes == nil || *input.IntervalMinutes < minPRWatchMinutes || *input.IntervalMinutes > maxPRWatchMinutes {
		failField(w, 400, "INVALID_PR_WATCH", fmt.Sprintf("interval_minutes must be between %d and %d.", minPRWatchMinutes, maxPRWatchMinutes), "interval_minutes")
		return
	}
	if *input.Enabled {
		if s.prScans == nil {
			fail(w, 503, "SCAN_ENGINE_UNAVAILABLE", "The scan engine is unavailable.")
			return
		}
		if _, err := s.prScans.Repository(r.Context(), work); err != nil {
			fail(w, http.StatusUnprocessableEntity, "WORKSPACE_REMOTE_UNSUPPORTED", err.Error())
			return
		}
	}
	watch := database.PRWatch{WorkspaceID: work.ID, Enabled: *input.Enabled, IntervalMinutes: *input.IntervalMinutes}
	if err := s.db.SavePRWatch(r.Context(), watch); err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not save the auto-poll setting.")
		return
	}
	writeJSON(w, http.StatusOK, watch)
}

// prWatcher is the poll loop's in-memory state. It lives only while the app
// runs; a restart forgets backoff and tried heads.
type prWatcher struct {
	next     map[string]time.Time // workspace ID -> next poll
	failures map[string]int       // workspace ID -> consecutive failures
	tried    map[string]string    // PR scan key -> head SHA last queued
}

func newPRWatcher() *prWatcher {
	return &prWatcher{next: map[string]time.Time{}, failures: map[string]int{}, tried: map[string]string{}}
}

// RunPRWatch polls opted-in workspaces until ctx ends. Only the app's
// server runs it, so polling happens only while the app is open. It checks
// once per tick, skips the whole tick in offline mode, and never posts.
func (s *Server) RunPRWatch(ctx context.Context, tick time.Duration) {
	watcher := newPRWatcher()
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.pollPRWatches(ctx, watcher, time.Now())
		}
	}
}

// pollPRWatches polls each due workspace in turn. Workspaces poll one after
// another and each auto-poll scan finishes before the next is queued, so
// at most one auto-poll scan is in flight.
func (s *Server) pollPRWatches(ctx context.Context, watcher *prWatcher, now time.Time) {
	if s.offlineCtx(ctx) {
		return
	}
	watches, err := s.db.EnabledPRWatches(ctx)
	if err != nil {
		s.log.Warn("auto-poll could not load watches", "error", err)
		return
	}
	live := map[string]bool{}
	for _, watch := range watches {
		live[watch.WorkspaceID] = true
		if ctx.Err() != nil {
			return
		}
		if now.Before(watcher.next[watch.WorkspaceID]) {
			continue
		}
		interval := time.Duration(watch.IntervalMinutes) * time.Minute
		err := s.pollPRWatch(ctx, watcher, watch.WorkspaceID)
		switch {
		case err == nil:
			delete(watcher.failures, watch.WorkspaceID)
			// Up to 10% jitter keeps workspaces sharing an interval from
			// hitting the forge in lockstep.
			watcher.next[watch.WorkspaceID] = now.Add(interval + rand.N(interval/10+1))
		case errors.Is(err, prscan.ErrOffline) || ctx.Err() != nil:
			return
		default:
			watcher.failures[watch.WorkspaceID]++
			delay := prWatchBackoff(interval, watcher.failures[watch.WorkspaceID])
			var retry *prscan.RetryAfterError
			if errors.As(err, &retry) && retry.After > delay {
				delay = retry.After
			}
			watcher.next[watch.WorkspaceID] = now.Add(delay)
			s.log.Warn("auto-poll failed", "workspace", watch.WorkspaceID, "retry_in", delay, "error", err)
		}
	}
	for id := range watcher.next {
		if !live[id] {
			delete(watcher.next, id)
			delete(watcher.failures, id)
		}
	}
}

// prWatchBackoff doubles the interval per consecutive failure, capped.
func prWatchBackoff(interval time.Duration, failures int) time.Duration {
	delay := interval << min(failures, 6)
	return min(delay, max(prWatchMaxBackoff, interval))
}

func (s *Server) pollPRWatch(ctx context.Context, watcher *prWatcher, workspaceID string) error {
	if s.prScans == nil || s.startDiff == nil {
		return fmt.Errorf("the scan engine is unavailable")
	}
	work, err := s.db.Workspace(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("load workspace: %w", err)
	}
	if problem := s.rootProblem(work.RootPath); problem != "" {
		return fmt.Errorf("workspace root is %s", problem)
	}
	targets, err := s.prScans.PollTargets(ctx, work, func(key, head string) bool { return watcher.tried[key] == head })
	if err != nil {
		return err
	}
	for _, target := range targets {
		if s.offlineCtx(ctx) {
			return prscan.ErrOffline
		}
		scan, err := s.startWatchedPRScan(ctx, work, target)
		if errors.Is(err, scans.ErrTooManyScans) {
			// The queue is busy with other scans; the rest wait for the
			// next interval rather than piling on.
			return nil
		}
		if err != nil {
			return err
		}
		watcher.tried[target.Key] = target.HeadSHA
		if err := s.waitScanDone(ctx, scan.ID); err != nil {
			return err
		}
	}
	return nil
}

// startWatchedPRScan queues one PR scan exactly like POST /pr-scans with no
// profile or fail_on: untrusted, base-commit config, same credential chain
// and app-owned store.
func (s *Server) startWatchedPRScan(ctx context.Context, work core.Workspace, target prscan.PollTarget) (core.Scan, error) {
	unlock := s.lockWorkspace(work.ID)
	defer unlock()
	req, err := s.prScans.BuildRequest(ctx, work, strconv.Itoa(target.Number), "")
	if err != nil {
		return core.Scan{}, err
	}
	return s.startDiff(ctx, work, req)
}

func (s *Server) waitScanDone(ctx context.Context, scanID string) error {
	ticker := time.NewTicker(prWatchScanCheck)
	defer ticker.Stop()
	for {
		scan, err := s.db.Scan(ctx, scanID)
		if err != nil || database.IsTerminalScanState(scan.State) {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// offlineCtx fails closed: background polling makes no network call when
// the offline setting cannot be read.
func (s *Server) offlineCtx(ctx context.Context) bool {
	settings, err := s.db.AppSettings(ctx)
	return err != nil || settings.Offline
}
