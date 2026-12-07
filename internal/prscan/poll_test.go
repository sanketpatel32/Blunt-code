package prscan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/auth"
	"bluntcode/internal/core"
	"bluntcode/internal/forge"
)

type pollForge struct {
	listForge
	tips     map[string]string
	tipErr   error
	tipCalls int
}

func (f *pollForge) BranchTip(_ context.Context, _ forge.RepoRef, branch string) (string, error) {
	f.tipCalls++
	if f.tipErr != nil {
		return "", f.tipErr
	}
	if sha, ok := f.tips[branch]; ok {
		return sha, nil
	}
	return "", &forge.Error{Err: forge.ErrNotFound, Message: "not found or no access"}
}

// TestPollTargetsScansOnlyChangedPRs pins A1: an unchanged PR (including a
// 12-character Bitbucket head) is never rescanned; a moved head or base tip
// is; an unpinned PR is scanned once per head.
func TestPollTargetsScansOnlyChangedPRs(t *testing.T) {
	head := strings.Repeat("a", 40)
	baseTip := strings.Repeat("b", 40)
	ff := &pollForge{
		listForge: listForge{prs: []forge.PR{
			{Number: 1, BaseBranch: "main", HeadSHA: head},                    // unchanged
			{Number: 2, BaseBranch: "main", HeadSHA: head[:12]},               // unchanged, Bitbucket-length head
			{Number: 3, BaseBranch: "main", HeadSHA: strings.Repeat("d", 40)}, // head moved
			{Number: 4, BaseBranch: "release", HeadSHA: head},                 // base moved
			{Number: 5, BaseBranch: "gone", HeadSHA: head},                    // base unreadable: no proof of change
			{Number: 6, BaseBranch: "main", HeadSHA: head},                    // scan running
			{Number: 7, BaseBranch: "main", HeadSHA: head},                    // never scanned
			{Number: 8, BaseBranch: "main", HeadSHA: head},                    // failed before pinning
		}},
		tips: map[string]string{"main": baseTip, "release": strings.Repeat("c", 40)},
	}
	svc := listService(fakeResolver{host: forge.HostGitHub}, &ff.listForge)
	svc.newForge = func(auth.Credential) (forge.Forge, error) { return ff, nil }
	meta := &core.PRScanMeta{HeadSHA: head, BaseTipSHA: baseTip}
	svc.SetScanLookup(func(_ context.Context, _ string, keys []string) (map[string]core.Scan, error) {
		out := map[string]core.Scan{}
		for i := 0; i < 5; i++ {
			out[keys[i]] = core.Scan{State: "completed", PRMeta: meta}
		}
		out[keys[5]] = core.Scan{State: "running"}
		out[keys[7]] = core.Scan{State: "failed"}
		return out, nil
	})
	work := core.Workspace{ID: "w1", RootPath: t.TempDir()}
	numbers := func(tried func(string, string) bool) string {
		targets, err := svc.PollTargets(context.Background(), work, tried)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, target := range targets {
			got = append(got, target.Number)
		}
		return fmt.Sprint(got)
	}
	if got := numbers(func(string, string) bool { return false }); got != "[3 4 7 8]" {
		t.Fatalf("targets = %s, want [3 4 7 8]", got)
	}
	if ff.tipCalls != 3 {
		t.Fatalf("BranchTip calls = %d, want once per distinct base (3)", ff.tipCalls)
	}
	tried := func(key, sha string) bool {
		return sha == head && strings.HasSuffix(key, "#7") || strings.HasSuffix(key, "#8")
	}
	if got := numbers(tried); got != "[3 4]" {
		t.Fatalf("targets after queueing #7 and #8 = %s, want [3 4]", got)
	}
}

func TestPollTargetsOfflineAndBackoff(t *testing.T) {
	work := core.Workspace{RootPath: t.TempDir()}
	never := func(string, string) bool { return false }
	t.Run("offline makes no forge call", func(t *testing.T) {
		ff := &listForge{}
		svc := listService(fakeResolver{host: forge.HostGitHub}, ff)
		svc.SetScanLookup(func(context.Context, string, []string) (map[string]core.Scan, error) { return nil, nil })
		svc.SetOfflineChecker(func(context.Context) bool { return true })
		if _, err := svc.PollTargets(context.Background(), work, never); !errors.Is(err, ErrOffline) || ff.listCalls != 0 {
			t.Fatalf("err = %v, list calls = %d; want ErrOffline and no forge call", err, ff.listCalls)
		}
	})
	t.Run("rate limit carries Retry-After and stays scrubbed", func(t *testing.T) {
		ff := &pollForge{listForge: listForge{prs: []forge.PR{{Number: 1, BaseBranch: "main", HeadSHA: strings.Repeat("a", 40)}}},
			tipErr: &forge.Error{StatusCode: 429, RetryAfter: 10 * time.Minute, Message: "slow down Bearer TESTSECRET"}}
		svc := listService(fakeResolver{host: forge.HostGitHub}, &ff.listForge)
		svc.newForge = func(auth.Credential) (forge.Forge, error) { return ff, nil }
		svc.SetScanLookup(func(_ context.Context, _ string, keys []string) (map[string]core.Scan, error) {
			return map[string]core.Scan{keys[0]: {State: "completed", PRMeta: &core.PRScanMeta{HeadSHA: strings.Repeat("a", 40), BaseTipSHA: strings.Repeat("b", 40)}}}, nil
		})
		_, err := svc.PollTargets(context.Background(), work, never)
		var retry *RetryAfterError
		if !errors.As(err, &retry) || retry.After != 10*time.Minute || strings.Contains(err.Error(), "TESTSECRET") {
			t.Fatalf("err = %v, want scrubbed RetryAfterError of 10m", err)
		}
	})
}
