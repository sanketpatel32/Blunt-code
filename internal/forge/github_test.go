package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func githubPRFixture(number int, owner, repo string) string {
	sha := sha40('a' + byte(number%6))
	fullName := owner + "/" + repo
	return fmt.Sprintf(`{
		"number": %d,
		"title": "Fix parser",
		"user": {"login": "alice", "id": 101},
		"html_url": "https://github.com/acme/app/pull/%d",
		"updated_at": "2026-12-01T10:20:30Z",
		"base": {"ref": "main"},
		"head": {
			"ref": "feature/x",
			"sha": %q,
			"repo": {
				"name": %q,
				"full_name": %q,
				"html_url": %q,
				"owner": {"login": %q}
			}
		},
		"requested_reviewers": [{"login": "bob", "id": 202}, {"login": "carol", "id": 303}]
	}`, number, number, sha, repo, fullName, "https://github.com/"+fullName, owner)
}

func TestGitHubGetPR(t *testing.T) {
	token := "github-test-token"
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/app/pulls/7" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("X-GitHub-Api-Version") == "" {
			t.Error("missing GitHub API version header")
		}
		writeJSON(w, http.StatusOK, githubPRFixture(7, "forkowner", "app"))
	}), Credential{Kind: CredentialBearer, Token: token})

	pr, err := client.GetPR(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7)
	if err != nil {
		t.Fatalf("GetPR() error = %v", err)
	}
	if pr.Number != 7 || pr.Title != "Fix parser" || pr.Author != "alice" || pr.URL != "https://github.com/acme/app/pull/7" {
		t.Fatalf("GetPR() basic fields = %#v", pr)
	}
	if pr.UpdatedAt.IsZero() || pr.BaseBranch != "main" || pr.HeadBranch != "feature/x" || len(pr.HeadSHA) != 40 {
		t.Fatalf("GetPR() branch/SHA fields = %#v", pr)
	}
	wantRepo := RepoRef{Host: HostGitHub, Owner: "forkowner", Repo: "app"}
	if pr.HeadRepo != wantRepo || !pr.FromFork {
		t.Fatalf("GetPR() head repo = %#v fork %v, want %#v fork", pr.HeadRepo, pr.FromFork, wantRepo)
	}
	if strings.Join(pr.RequestedReviewers, ",") != "bob,carol" {
		t.Fatalf("reviewers = %v", pr.RequestedReviewers)
	}
	if pr.AuthorID != "101" || strings.Join(pr.RequestedReviewerIDs, ",") != "202,303" {
		t.Fatalf("account IDs = %q %v, want 101 [202 303]", pr.AuthorID, pr.RequestedReviewerIDs)
	}
	requests := transport.snapshot()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	requireProductionRequest(t, requests[0], gitHubAPIHost)
	if requests[0].Authorization != "Bearer "+token {
		t.Fatalf("Authorization wire format = %q", requests[0].Authorization)
	}
	if requests[0].Accept != "application/vnd.github+json" {
		t.Fatalf("Accept = %q", requests[0].Accept)
	}
}

func TestGitHubListOpenPRs(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/app/pulls" {
			t.Errorf("path = %q", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("state") != "open" || query.Get("per_page") != "50" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		writeJSON(w, http.StatusOK, "["+githubPRFixture(8, "acme", "app")+"]")
	}), Credential{})

	prs, _, err := client.ListOpenPRs(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"})
	if err != nil {
		t.Fatalf("ListOpenPRs() error = %v", err)
	}
	if len(prs) != 1 || prs[0].Number != 8 || prs[0].FromFork {
		t.Fatalf("ListOpenPRs() = %#v", prs)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
	requireProductionRequest(t, transport.snapshot()[0], gitHubAPIHost)
}

func TestGitHubListOpenPRsPaginatesSameHost(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("page") {
		case "":
			w.Header().Set("Link", "<https://api.github.com/repos/acme/app/pulls?state=open&per_page=50&page=2>; rel=\"next\"")
			writeJSON(w, http.StatusOK, "["+githubPRFixture(1, "acme", "app")+"]")
		case "2":
			writeJSON(w, http.StatusOK, "["+githubPRFixture(2, "forkowner", "app")+"]")
		default:
			t.Errorf("unexpected page query %q", r.URL.RawQuery)
			writeJSON(w, http.StatusBadRequest, `{"message":"bad page"}`)
		}
	}), Credential{})

	prs, _, err := client.ListOpenPRs(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"})
	if err != nil {
		t.Fatalf("ListOpenPRs() error = %v", err)
	}
	if len(prs) != 2 || prs[0].Number != 1 || prs[1].Number != 2 {
		t.Fatalf("ListOpenPRs() = %#v", prs)
	}
	requests := transport.snapshot()
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	for _, got := range requests {
		requireProductionRequest(t, got, gitHubAPIHost)
	}
	if requests[1].RawQuery == "" || !strings.Contains(requests[1].RawQuery, "page=2") {
		t.Fatalf("second page query = %q", requests[1].RawQuery)
	}
}

func githubDeletedForkPRFixture(number int) string {
	return strings.Replace(githubPRFixture(number, "gone", "app"), `"repo": {`, `"repo": null, "was_repo": {`, 1)
}

// TestGitHubListOpenPRsSkipsUnreadablePR pins the list contract: one
// deleted-fork (or otherwise unconvertible) PR in the middle of a page is
// counted and skipped instead of failing the whole list.
func TestGitHubListOpenPRsSkipsUnreadablePR(t *testing.T) {
	client, _ := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/pulls/2") {
			writeJSON(w, http.StatusOK, githubDeletedForkPRFixture(2))
			return
		}
		writeJSON(w, http.StatusOK, "["+githubPRFixture(1, "acme", "app")+","+githubDeletedForkPRFixture(2)+","+githubPRFixture(3, "forkowner", "app")+"]")
	}), Credential{})
	repo := RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}

	prs, omitted, err := client.ListOpenPRs(context.Background(), repo)
	if err != nil {
		t.Fatalf("ListOpenPRs() error = %v", err)
	}
	if len(prs) != 2 || prs[0].Number != 1 || prs[1].Number != 3 || omitted != 1 {
		t.Fatalf("ListOpenPRs() = %d PRs %#v, omitted %d; want #1 and #3, omitted 1", len(prs), prs, omitted)
	}
	if _, err := client.GetPR(context.Background(), repo, 2); !errors.Is(err, ErrDeletedFork) {
		t.Fatalf("GetPR(deleted fork) error = %v, want ErrDeletedFork", err)
	}
}

func TestGitHubListOpenPRsRefusesOffHostPaginationBeforeTransport(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "<https://evil.example/repos/acme/app/pulls?page=2>; rel=\"next\"")
		writeJSON(w, http.StatusOK, "["+githubPRFixture(1, "acme", "app")+"]")
	}), Credential{})

	_, _, err := client.ListOpenPRs(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"})
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("ListOpenPRs() error = %v, want ErrProtocol", err)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("off-host pagination reached transport: requests = %d, want 1", got)
	}
}

func TestGitHubBranchTip(t *testing.T) {
	sha := sha40('f')
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/app/git/ref/heads/feature/x" {
			t.Errorf("path = %q", r.URL.Path)
		}
		writeJSON(w, http.StatusOK, fmt.Sprintf(`{"object":{"sha":%q}}`, sha))
	}), Credential{})

	got, err := client.BranchTip(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, "feature/x")
	if err != nil {
		t.Fatalf("BranchTip() error = %v", err)
	}
	if got != sha {
		t.Fatalf("BranchTip() = %q, want %q", got, sha)
	}
	requireProductionRequest(t, transport.snapshot()[0], gitHubAPIHost)
}

func TestGitHubBranchTipRejectsUnsafeBranchBeforeTransport(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unsafe branch reached transport")
		writeJSON(w, http.StatusOK, `{}`)
	}), Credential{})
	if _, err := client.BranchTip(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, "../x"); err == nil {
		t.Fatal("BranchTip() accepted an unsafe branch")
	}
	if got := len(transport.snapshot()); got != 0 {
		t.Fatalf("requests = %d, want 0", got)
	}
}

func TestGitHubAuthErrorIsSentinelAndRedacted(t *testing.T) {
	token := "github-secret-token"
	client, _ := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusUnauthorized, `{"message":"bad token github-secret-token Authorization: Bearer github-secret-token"}`)
	}), Credential{Kind: CredentialBearer, Token: token})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7)
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("GetPR() error = %v, want ErrAuth", err)
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("error leaked credential: %q", err.Error())
	}
}

func TestGitHubNotFoundError(t *testing.T) {
	client, _ := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, `{"message":"Not Found"}`)
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetPR() error = %v, want ErrNotFound", err)
	}
	if !strings.Contains(err.Error(), "not found or no access") {
		t.Fatalf("GetPR() error text = %q", err.Error())
	}
}

func TestGitHubIdentity(t *testing.T) {
	client, _ := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" {
			t.Errorf("path = %q", r.URL.Path)
		}
		writeJSON(w, http.StatusOK, `{"login":"alice","name":"Alice A","id":123}`)
	}), Credential{Kind: CredentialBearer, Token: "github-test-token"})

	identity, err := client.Identity(context.Background())
	if err != nil {
		t.Fatalf("Identity() error = %v", err)
	}
	if identity.Username != "alice" || identity.DisplayName != "Alice A" || identity.ID != "123" {
		t.Fatalf("Identity() = %#v", identity)
	}
}

func TestGitHubAnonymousIdentityDoesNotCallNetwork(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("anonymous identity reached transport")
		writeJSON(w, http.StatusOK, `{}`)
	}), Credential{})
	if _, err := client.Identity(context.Background()); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("Identity() error = %v, want ErrNoIdentity", err)
	}
	if got := len(transport.snapshot()); got != 0 {
		t.Fatalf("requests = %d, want 0", got)
	}
}

func TestGitHubRejectsCrossHostHeadRepoSpoofing(t *testing.T) {
	body := strings.Replace(githubPRFixture(7, "forkowner", "app"), "https://github.com/forkowner/app", "https://evil.example/forkowner/app", 1)
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, body)
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7)
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("GetPR() error = %v, want ErrProtocol", err)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestGitHubRejectsRedirect(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/repos/acme/app/pulls/7", http.StatusFound)
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7)
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("GetPR() error = %v, want ErrProtocol", err)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("redirect was followed: requests = %d, want 1", got)
	}
}

func TestGitHubHonorsRetryAfterWithinContext(t *testing.T) {
	calls := 0
	client, _ := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "0")
			writeJSON(w, http.StatusTooManyRequests, `{"message":"rate limited"}`)
			return
		}
		writeJSON(w, http.StatusOK, githubPRFixture(7, "acme", "app"))
	}), Credential{})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := client.GetPR(ctx, RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7); err != nil {
		t.Fatalf("GetPR() error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want retry after Retry-After", calls)
	}
}

func TestGitHubRetryWaitIsBoundByContext(t *testing.T) {
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "5")
		writeJSON(w, http.StatusTooManyRequests, `{"message":"rate limited"}`)
	}), Credential{})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := client.GetPR(ctx, RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("GetPR() error = %v, want context deadline", err)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("requests = %d, want 1 before context-bound wait", got)
	}
}
