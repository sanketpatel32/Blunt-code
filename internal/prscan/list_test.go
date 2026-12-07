package prscan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"bluntcode/internal/auth"
	"bluntcode/internal/core"
	"bluntcode/internal/forge"
)

type listForge struct {
	forge.Forge
	prs         []forge.PR
	omitted     int
	listErr     error
	identity    forge.Identity
	identityErr error
	listCalls   int
}

func (f *listForge) ListOpenPRs(context.Context, forge.RepoRef) ([]forge.PR, int, error) {
	f.listCalls++
	return f.prs, f.omitted, f.listErr
}
func (f *listForge) Identity(context.Context) (forge.Identity, error) {
	return f.identity, f.identityErr
}

type anonResolver struct{}

func (anonResolver) ResolveForRepository(_ context.Context, host forge.Host, _ forge.RepoRef) (auth.Resolution, error) {
	return auth.Resolution{Credential: auth.Anonymous(host)}, nil
}

func listService(resolver CredentialResolver, ff *listForge) *Service {
	svc := NewService(nil, resolver)
	svc.readOrigin = func(context.Context, string) (string, error) { return "git@github.com:acme/app.git", nil }
	svc.newForge = func(auth.Credential) (forge.Forge, error) { return ff, nil }
	return svc
}

func TestListOpenFiltersByIdentity(t *testing.T) {
	ff := &listForge{
		prs: []forge.PR{
			{Number: 1, Author: "Alice", AuthorID: "acct-alice", RequestedReviewers: []string{"bob"}, RequestedReviewerIDs: []string{"acct-bob"}},
			{Number: 2, Author: "bob", AuthorID: "acct-bob", RequestedReviewers: []string{"ALICE"}, RequestedReviewerIDs: []string{"acct-alice"}},
			{Number: 3, Author: "carol", AuthorID: "acct-carol"},
			// Spoofs: names copy alice's, IDs do not. Neither may match.
			{Number: 4, Author: "alice", AuthorID: "acct-mallory"},
			{Number: 5, Author: "mallory", AuthorID: "acct-mallory", RequestedReviewers: []string{"alice"}, RequestedReviewerIDs: []string{"acct-mallory"}},
		},
		omitted:  2,
		identity: forge.Identity{Username: "alice", ID: "acct-alice"},
	}
	svc := listService(fakeResolver{host: forge.HostGitHub}, ff)
	work := core.Workspace{RootPath: t.TempDir()}
	for filter, want := range map[string][]int{"": {1, 2, 3, 4, 5}, FilterMine: {1}, FilterReview: {2}} {
		list, err := svc.ListOpen(context.Background(), work, filter)
		if err != nil {
			t.Fatalf("filter %q: %v", filter, err)
		}
		var got []int
		for _, item := range list.Items {
			got = append(got, item.Number)
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("filter %q = %v, want %v", filter, got, want)
		}
		if list.Repository != "github.com/acme/app" || list.Omitted != 2 {
			t.Fatalf("repository = %q omitted = %d", list.Repository, list.Omitted)
		}
	}
}

// TestListOpenIdentityMatchIgnoresNames: a PR whose author is the user but
// whose display name differs still matches, and an identity with no account
// ID refuses the filter rather than falling back to spoofable names.
func TestListOpenIdentityMatchIgnoresNames(t *testing.T) {
	work := core.Workspace{RootPath: t.TempDir()}
	ff := &listForge{
		prs:      []forge.PR{{Number: 9, Author: "Renamed Alice", AuthorID: "{alice-uuid}", RequestedReviewerIDs: []string{"{alice-uuid}"}}},
		identity: forge.Identity{Username: "alice", ID: "{alice-uuid}"},
	}
	svc := listService(fakeResolver{host: forge.HostGitHub}, ff)
	for _, filter := range []string{FilterMine, FilterReview} {
		list, err := svc.ListOpen(context.Background(), work, filter)
		if err != nil || len(list.Items) != 1 || list.Items[0].Number != 9 {
			t.Fatalf("filter %q = %+v (%v), want #9 matched by account ID", filter, list.Items, err)
		}
	}
	ff.identity = forge.Identity{Username: "alice"}
	for _, filter := range []string{FilterMine, FilterReview} {
		if _, err := svc.ListOpen(context.Background(), work, filter); !errors.Is(err, forge.ErrNoIdentity) {
			t.Fatalf("filter %q without account ID: err = %v, want ErrNoIdentity", filter, err)
		}
	}
}

type tipForge struct {
	listForge
	tips     map[string]string
	tipCalls map[string]int
}

func (f *tipForge) BranchTip(_ context.Context, _ forge.RepoRef, branch string) (string, error) {
	f.tipCalls[branch]++
	if sha, ok := f.tips[branch]; ok {
		return sha, nil
	}
	return "", errors.New("branch unreadable")
}

// TestListOpenAttachesVerdictAndStaleness pins the P6 stale rule: a verdict
// is stale when !SHAMatches(scan head, PR head) or BranchTip(base) differs
// from the scan's base tip, and BranchTip runs once per distinct base.
func TestListOpenAttachesVerdictAndStaleness(t *testing.T) {
	head := strings.Repeat("a", 40)
	baseTip := strings.Repeat("b", 40)
	movedTip := strings.Repeat("c", 40)
	ff := &tipForge{
		listForge: listForge{
			identity: forge.Identity{ID: "acct-alice"},
			prs: []forge.PR{
				{Number: 1, BaseBranch: "main", HeadSHA: head},                    // fresh
				{Number: 2, BaseBranch: "main", HeadSHA: head[:12]},               // fresh, Bitbucket-length head
				{Number: 3, BaseBranch: "main", HeadSHA: strings.Repeat("d", 40)}, // head moved
				{Number: 4, BaseBranch: "release", HeadSHA: head},                 // base moved
				{Number: 5, BaseBranch: "gone", HeadSHA: head},                    // base unreadable
				{Number: 6, BaseBranch: "main", HeadSHA: head},                    // still running
				{Number: 7, BaseBranch: "main", HeadSHA: head},                    // never scanned
			},
		},
		tips:     map[string]string{"main": baseTip, "release": movedTip},
		tipCalls: map[string]int{},
	}
	svc := listService(fakeResolver{host: forge.HostGitHub}, &ff.listForge)
	svc.newForge = func(auth.Credential) (forge.Forge, error) { return ff, nil }
	meta := &core.PRScanMeta{HeadSHA: head, BaseTipSHA: baseTip}
	done := func(id string) core.Scan {
		return core.Scan{ID: id, State: "completed", DiffVerdict: "warn", PRMeta: meta}
	}
	var gotWorkspace string
	svc.SetScanLookup(func(_ context.Context, workspaceID string, keys []string) (map[string]core.Scan, error) {
		gotWorkspace = workspaceID
		if len(keys) != 7 || keys[0] != "github.com/acme/app#1" {
			t.Fatalf("keys = %v", keys)
		}
		return map[string]core.Scan{
			keys[0]: done("s1"), keys[1]: done("s2"), keys[2]: done("s3"), keys[3]: done("s4"), keys[4]: done("s5"),
			keys[5]: {ID: "s6", State: "running"},
		}, nil
	})
	list, err := svc.ListOpen(context.Background(), core.Workspace{ID: "w1", RootPath: t.TempDir()}, "")
	if err != nil {
		t.Fatal(err)
	}
	if gotWorkspace != "w1" || !list.IdentityAvailable {
		t.Fatalf("workspace=%q identity_available=%v", gotWorkspace, list.IdentityAvailable)
	}
	want := map[int]string{1: "", 2: "", 3: StaleHeadMoved, 4: StaleBaseMoved, 5: StaleUnverified, 6: ""}
	for _, item := range list.Items {
		if item.Number == 7 {
			if item.Scan != nil {
				t.Fatalf("#7 was never scanned but carries %+v", item.Scan)
			}
			continue
		}
		if item.Scan == nil || item.Scan.StaleReason != want[item.Number] || item.Scan.Stale != (want[item.Number] != "") {
			t.Fatalf("#%d scan = %+v, want stale reason %q", item.Number, item.Scan, want[item.Number])
		}
	}
	if running := list.Items[5].Scan; running.Verdict != "" || running.State != "running" {
		t.Fatalf("running scan must not carry a verdict: %+v", running)
	}
	if list.Items[0].Scan.Verdict != "warn" {
		t.Fatalf("verdict = %q", list.Items[0].Scan.Verdict)
	}
	for branch, calls := range ff.tipCalls {
		if calls != 1 {
			t.Fatalf("BranchTip(%s) called %d times, want once per base", branch, calls)
		}
	}
	if ff.tipCalls["main"] != 1 || ff.tipCalls["release"] != 1 || ff.tipCalls["gone"] != 1 {
		t.Fatalf("tip calls = %v", ff.tipCalls)
	}
}

func TestListOpenIdentityProbeNeverFailsUnfilteredList(t *testing.T) {
	work := core.Workspace{RootPath: t.TempDir()}
	ff := &listForge{prs: []forge.PR{{Number: 1}}, identityErr: &forge.Error{Err: forge.ErrNoIdentity}}
	list, err := listService(fakeResolver{host: forge.HostGitHub}, ff).ListOpen(context.Background(), work, "")
	if err != nil || list.IdentityAvailable || len(list.Items) != 1 {
		t.Fatalf("list = %+v, err = %v; want items with identity_available=false", list, err)
	}
	anon, err := listService(anonResolver{}, &listForge{identity: forge.Identity{ID: "x"}}).ListOpen(context.Background(), work, "")
	if err != nil || anon.IdentityAvailable {
		t.Fatalf("anonymous list = %+v, err = %v; want no identity", anon, err)
	}
}

func TestListOpenFailsHonestly(t *testing.T) {
	work := core.Workspace{RootPath: t.TempDir()}
	t.Run("offline makes no forge call", func(t *testing.T) {
		ff := &listForge{}
		svc := listService(fakeResolver{host: forge.HostGitHub}, ff)
		svc.SetOfflineChecker(func(context.Context) bool { return true })
		if _, err := svc.ListOpen(context.Background(), work, ""); !errors.Is(err, ErrOffline) {
			t.Fatalf("err = %v, want ErrOffline", err)
		}
		if ff.listCalls != 0 {
			t.Fatalf("offline list reached the forge %d times", ff.listCalls)
		}
	})
	t.Run("filter without identity", func(t *testing.T) {
		ff := &listForge{identityErr: &forge.Error{Host: forge.HostGitHub, Op: "identity", Err: forge.ErrNoIdentity, Message: "no identity"}}
		svc := listService(fakeResolver{host: forge.HostGitHub}, ff)
		if _, err := svc.ListOpen(context.Background(), work, FilterMine); !errors.Is(err, forge.ErrNoIdentity) {
			t.Fatalf("err = %v, want ErrNoIdentity", err)
		}
	})
	t.Run("anonymous not found names auth login", func(t *testing.T) {
		ff := &listForge{listErr: &forge.Error{Host: forge.HostGitHub, Op: "list pull requests", Err: forge.ErrNotFound, StatusCode: 404, Message: "not found or no access"}}
		svc := listService(anonResolver{}, ff)
		_, err := svc.ListOpen(context.Background(), work, "")
		if !errors.Is(err, forge.ErrNotFound) || !strings.Contains(err.Error(), "bluntcode auth login github") {
			t.Fatalf("err = %v, want not-found with auth hint", err)
		}
	})
	t.Run("credential never leaks", func(t *testing.T) {
		ff := &listForge{listErr: &forge.Error{Host: forge.HostGitHub, Op: "list pull requests", Err: forge.ErrAuth, StatusCode: 401, Message: "rejected Bearer TESTSECRET"}}
		svc := listService(fakeResolver{host: forge.HostGitHub}, ff)
		_, err := svc.ListOpen(context.Background(), work, "")
		if !errors.Is(err, forge.ErrAuth) || strings.Contains(err.Error(), "TESTSECRET") {
			t.Fatalf("err = %v, want scrubbed ErrAuth", err)
		}
	})
	t.Run("bad filter", func(t *testing.T) {
		svc := listService(fakeResolver{host: forge.HostGitHub}, &listForge{})
		if _, err := svc.ListOpen(context.Background(), work, "everyone"); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("err = %v, want ErrInvalidInput", err)
		}
	})
}
