package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/prscan"
	"bluntcode/internal/scans"
)

func TestPutPRWatchValidatesAndPersists(t *testing.T) {
	s := testServer(t)
	ctx := context.Background()
	work, err := s.db.CreateWorkspace(ctx, core.Workspace{Name: "repo", RootPath: t.TempDir(), GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	put := func(body string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		testHandler(s).ServeHTTP(res, httptest.NewRequest(http.MethodPut, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/pr-watch", strings.NewReader(body)))
		return res
	}
	for _, tc := range []struct {
		body string
		want int
		code string
	}{
		{`{"interval_minutes":5}`, 400, `"field":"enabled"`},
		{`{"enabled":true}`, 400, `"field":"interval_minutes"`},
		{`{"enabled":true,"interval_minutes":4}`, 400, `"field":"interval_minutes"`},
		{`{"enabled":true,"interval_minutes":1441}`, 400, `"field":"interval_minutes"`},
		{`{"enabled":true,"interval_minutes":5,"post":true}`, 400, "INVALID_JSON"},
		// The temp dir has no origin remote, so the real service refuses.
		{`{"enabled":true,"interval_minutes":5}`, 422, "WORKSPACE_REMOTE_UNSUPPORTED"},
	} {
		if res := put(tc.body); res.Code != tc.want || !strings.Contains(res.Body.String(), tc.code) {
			t.Fatalf("%s: status=%d body=%s, want %d/%s", tc.body, res.Code, res.Body.String(), tc.want, tc.code)
		}
	}
	s.prScans = &fakePoller{}
	if res := put(`{"enabled":true,"interval_minutes":15}`); res.Code != 200 || !strings.Contains(res.Body.String(), `"enabled":true,"interval_minutes":15`) {
		t.Fatalf("enable: status=%d body=%s", res.Code, res.Body.String())
	}
	if watches, _ := s.db.EnabledPRWatches(ctx); len(watches) != 1 || watches[0].IntervalMinutes != 15 {
		t.Fatalf("watches = %+v", watches)
	}
	if res := put(`{"enabled":false,"interval_minutes":15}`); res.Code != 200 {
		t.Fatalf("disable: status=%d", res.Code)
	}
	if watches, _ := s.db.EnabledPRWatches(ctx); len(watches) != 0 {
		t.Fatalf("disabled watch still listed: %+v", watches)
	}
	_ = put(`{"enabled":true,"interval_minutes":15}`)
	if err := s.db.DeleteWorkspace(ctx, work.ID); err != nil {
		t.Fatal(err)
	}
	if watches, _ := s.db.EnabledPRWatches(ctx); len(watches) != 0 {
		t.Fatalf("watch outlived its workspace: %+v", watches)
	}
}

type fakePoller struct {
	prScanRequestBuilder
	mu        sync.Mutex
	targets   []prscan.PollTarget
	err       error
	pollCalls int
	tried     func(key, head string) bool
	comments  int
}

func (f *fakePoller) Repository(context.Context, core.Workspace) (string, error) {
	return "github.com/acme/app", nil
}

func (f *fakePoller) PollTargets(_ context.Context, _ core.Workspace, tried func(key, head string) bool) ([]prscan.PollTarget, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pollCalls++
	f.tried = tried
	return f.targets, f.err
}

func (f *fakePoller) BuildRequest(_ context.Context, _ core.Workspace, pr, profile string) (scans.DiffRequest, error) {
	if profile != "" {
		return scans.DiffRequest{}, errors.New("auto-poll must not pick a profile")
	}
	return scans.DiffRequest{DiffSource: "pr", DiffKey: pr, Untrusted: true}, nil
}

func (f *fakePoller) Comment(context.Context, string, prscan.CommentRequest) (prscan.CommentResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.comments++
	return prscan.CommentResult{}, errors.New("auto-poll must never post")
}

// TestPollPRWatchesSchedulesScansOneAtATime: due workspaces poll, each
// auto scan finishes before the next is queued, nothing posts, offline
// pauses polling, errors back off (honouring Retry-After), and removed
// workspaces drop out of the schedule.
func TestPollPRWatchesSchedulesScansOneAtATime(t *testing.T) {
	prWatchScanCheck = 5 * time.Millisecond
	t.Cleanup(func() { prWatchScanCheck = 2 * time.Second })
	s := testServer(t)
	ctx := context.Background()
	work, err := s.db.CreateWorkspace(ctx, core.Workspace{Name: "repo", RootPath: t.TempDir(), GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.SavePRWatch(ctx, database.PRWatch{WorkspaceID: work.ID, Enabled: true, IntervalMinutes: 10}); err != nil {
		t.Fatal(err)
	}
	fake := &fakePoller{targets: []prscan.PollTarget{{Number: 3, Key: "k3", HeadSHA: "h3"}, {Number: 4, Key: "k4", HeadSHA: "h4"}}}
	s.prScans = fake
	var started []string
	var inFlight sync.WaitGroup
	s.startDiff = func(ctx context.Context, w core.Workspace, req scans.DiffRequest) (core.Scan, error) {
		if !req.Untrusted || req.DiffSource != "pr" {
			t.Errorf("auto-poll request lost the PR scan trust settings: %+v", req)
		}
		scan, err := s.db.CreateScan(ctx, core.Scan{WorkspaceID: w.ID, Kind: core.ScanKindDiff, State: "running", DiffKey: req.DiffKey})
		if err != nil {
			return core.Scan{}, err
		}
		for _, id := range started {
			if prev, _ := s.db.Scan(ctx, id); !database.IsTerminalScanState(prev.State) {
				t.Errorf("scan for %s queued while %s was %s", req.DiffKey, id, prev.State)
			}
		}
		started = append(started, scan.ID)
		inFlight.Add(1)
		go func() {
			defer inFlight.Done()
			time.Sleep(20 * time.Millisecond)
			_ = s.db.CompleteScan(context.Background(), scan.ID, "completed", "")
		}()
		return scan, nil
	}
	watcher := newPRWatcher()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	s.pollPRWatches(ctx, watcher, now)
	inFlight.Wait()
	if len(started) != 2 || fake.pollCalls != 1 {
		t.Fatalf("started=%d polls=%d, want 2 scans from 1 poll", len(started), fake.pollCalls)
	}
	if !fake.tried("k3", "h3") || fake.tried("k3", "other") {
		t.Fatal("queued heads are not reported as tried")
	}
	next := watcher.next[work.ID]
	if next.Before(now.Add(10*time.Minute)) || next.After(now.Add(11*time.Minute)) {
		t.Fatalf("next poll = %v, want interval plus at most 10%% jitter", next.Sub(now))
	}

	fake.targets = nil
	s.pollPRWatches(ctx, watcher, now.Add(5*time.Minute))
	if fake.pollCalls != 1 {
		t.Fatal("polled before the interval elapsed")
	}

	settings, _ := s.db.AppSettings(ctx)
	settings.Offline = true
	if err := s.db.SaveAppSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	s.pollPRWatches(ctx, watcher, now.Add(time.Hour))
	if fake.pollCalls != 1 {
		t.Fatal("offline mode did not pause polling")
	}
	settings.Offline = false
	if err := s.db.SaveAppSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}

	fake.err = errors.New("forge down")
	at := now.Add(time.Hour)
	s.pollPRWatches(ctx, watcher, at)
	if got := watcher.next[work.ID].Sub(at); got != 20*time.Minute {
		t.Fatalf("first failure backoff = %v, want 20m", got)
	}
	fake.err = &prscan.RetryAfterError{Err: errors.New("rate limited"), After: 3 * time.Hour}
	at = at.Add(20 * time.Minute)
	s.pollPRWatches(ctx, watcher, at)
	if got := watcher.next[work.ID].Sub(at); got != 3*time.Hour {
		t.Fatalf("Retry-After backoff = %v, want 3h", got)
	}
	if got := prWatchBackoff(10*time.Minute, 50); got != prWatchMaxBackoff {
		t.Fatalf("backoff cap = %v", got)
	}

	if err := s.db.DeleteWorkspace(ctx, work.ID); err != nil {
		t.Fatal(err)
	}
	s.pollPRWatches(ctx, watcher, at.Add(24*time.Hour))
	if _, ok := watcher.next[work.ID]; ok {
		t.Fatal("removed workspace is still scheduled")
	}
	if fake.comments != 0 {
		t.Fatalf("auto-poll posted %d comments", fake.comments)
	}
}

func TestRunPRWatchStopsWithContext(t *testing.T) {
	s := testServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.RunPRWatch(ctx, time.Millisecond)
	}()
	time.Sleep(10 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunPRWatch did not stop after cancel")
	}
}
