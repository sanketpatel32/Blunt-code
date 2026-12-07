package forge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func bitbucketPRFixture(id int, owner, repo string) string {
	return bitbucketPRFixtureWithSourceRepository(id, owner, repo, fmt.Sprintf(`{
		"name": %q,
		"full_name": %q,
		"links": {"html": {"href": %q}}
	}`, repo, owner+"/"+repo, "https://bitbucket.org/"+owner+"/"+repo))
}

func bitbucketPRFixtureWithSourceRepository(id int, owner, repo, sourceRepository string) string {
	hash := sha40('b')[:12]
	return fmt.Sprintf(`{
		"id": %d,
		"title": "Fix parser",
		"author": {"display_name": "Alice A", "nickname": "alice", "account_id": "acct-1"},
		"links": {"html": {"href": "https://bitbucket.org/acme/app/pull-requests/%d"}},
		"updated_on": "2026-12-01T10:20:30+00:00",
		"destination": {
			"repository": {"name":"app","full_name":"acme/app","links":{"html":{"href":"https://bitbucket.org/acme/app"}}},
			"branch": {"name": "main"},
			"commit": {"hash": %q}
		},
		"source": {
			"repository": %s,
			"branch": {"name": "feature/x"},
			"commit": {"hash": %q}
		},
		"reviewers": [
			{"display_name": "Bob B", "nickname": "bob", "account_id": "acct-2"},
			{"display_name": "Carol C", "nickname": "carol", "uuid": "{carol-uuid}"}
		]
	}`, id, id, sha40('c'), sourceRepository, hash)
}

func bitbucketBasicCredential() Credential {
	return Credential{Kind: CredentialBasic, Username: "dev@example.test", Token: "bitbucket-secret-token"}
}

func TestBitbucketGetPR(t *testing.T) {
	credential := bitbucketBasicCredential()
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2.0/repositories/acme/app/pullrequests/45" {
			t.Errorf("path = %q", r.URL.Path)
		}
		writeJSON(w, http.StatusOK, bitbucketPRFixture(45, "forkws", "app"))
	}), credential)

	pr, err := client.GetPR(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"}, 45)
	if err != nil {
		t.Fatalf("GetPR() error = %v", err)
	}
	if pr.Number != 45 || pr.Title != "Fix parser" || pr.Author != "alice" || pr.URL != "https://bitbucket.org/acme/app/pull-requests/45" {
		t.Fatalf("GetPR() basic fields = %#v", pr)
	}
	if pr.UpdatedAt.IsZero() || pr.BaseBranch != "main" || pr.HeadBranch != "feature/x" || len(pr.HeadSHA) != 12 {
		t.Fatalf("GetPR() branch/SHA fields = %#v", pr)
	}
	wantRepo := RepoRef{Host: HostBitbucket, Owner: "forkws", Repo: "app"}
	if pr.HeadRepo != wantRepo || !pr.FromFork {
		t.Fatalf("GetPR() head repo = %#v fork %v, want %#v fork", pr.HeadRepo, pr.FromFork, wantRepo)
	}
	if strings.Join(pr.RequestedReviewers, ",") != "bob,carol" {
		t.Fatalf("reviewers = %v", pr.RequestedReviewers)
	}
	if pr.AuthorID != "acct-1" || strings.Join(pr.RequestedReviewerIDs, ",") != "acct-2,{carol-uuid}" {
		t.Fatalf("account IDs = %q %v, want acct-1 [acct-2 {carol-uuid}]", pr.AuthorID, pr.RequestedReviewerIDs)
	}
	requests := transport.snapshot()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	requireProductionRequest(t, requests[0], bitbucketAPIHost)
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Username+":"+credential.Token))
	if requests[0].Authorization != wantAuth {
		t.Fatalf("Authorization wire format = %q", requests[0].Authorization)
	}
	if requests[0].Accept != "application/json" {
		t.Fatalf("Accept = %q", requests[0].Accept)
	}
}

func TestBitbucketListOpenPRs(t *testing.T) {
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2.0/repositories/acme/app/pullrequests" {
			t.Errorf("path = %q", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("state") != "OPEN" || query.Get("fields") != "+values.reviewers" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		writeJSON(w, http.StatusOK, `{"pagelen":1,"page":1,"values":[`+bitbucketPRFixture(46, "acme", "app")+`]}`)
	}), Credential{})

	prs, _, err := client.ListOpenPRs(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"})
	if err != nil {
		t.Fatalf("ListOpenPRs() error = %v", err)
	}
	if len(prs) != 1 || prs[0].Number != 46 || prs[0].FromFork {
		t.Fatalf("ListOpenPRs() = %#v", prs)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
	requireProductionRequest(t, transport.snapshot()[0], bitbucketAPIHost)
}

func TestBitbucketListOpenPRsPaginatesSameHost(t *testing.T) {
	next := "https://api.bitbucket.org/2.0/repositories/acme/app/pullrequests?state=OPEN&fields=%2Bvalues.reviewers&page=2"
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("page") {
		case "":
			writeJSON(w, http.StatusOK, `{"pagelen":1,"page":1,"next":"`+next+`","values":[`+bitbucketPRFixture(1, "acme", "app")+`]}`)
		case "2":
			writeJSON(w, http.StatusOK, `{"pagelen":1,"page":2,"values":[`+bitbucketPRFixture(2, "forkws", "app")+`]}`)
		default:
			t.Errorf("unexpected page query %q", r.URL.RawQuery)
			writeJSON(w, http.StatusBadRequest, `{"error":{"message":"bad page"}}`)
		}
	}), Credential{})

	prs, _, err := client.ListOpenPRs(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"})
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
		requireProductionRequest(t, got, bitbucketAPIHost)
	}
	if requests[1].RawQuery == "" || !strings.Contains(requests[1].RawQuery, "page=2") {
		t.Fatalf("second page query = %q", requests[1].RawQuery)
	}
}

// TestBitbucketListOpenPRsSkipsUnreadablePR: a deleted-fork PR in the middle
// of the page is counted and skipped, never fatal to the list.
func TestBitbucketListOpenPRsSkipsUnreadablePR(t *testing.T) {
	client, _ := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"values":[`+bitbucketPRFixture(1, "acme", "app")+`,`+bitbucketPRFixtureWithSourceRepository(2, "gone", "app", "null")+`,`+bitbucketPRFixture(3, "forkws", "app")+`]}`)
	}), Credential{})

	prs, omitted, err := client.ListOpenPRs(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"})
	if err != nil {
		t.Fatalf("ListOpenPRs() error = %v", err)
	}
	if len(prs) != 2 || prs[0].Number != 1 || prs[1].Number != 3 || omitted != 1 {
		t.Fatalf("ListOpenPRs() = %d PRs %#v, omitted %d; want #1 and #3, omitted 1", len(prs), prs, omitted)
	}
}

func TestBitbucketListOpenPRsRefusesOffHostPaginationBeforeTransport(t *testing.T) {
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"pagelen":1,"page":1,"next":"https://evil.example/2.0/repositories/acme/app/pullrequests?page=2","values":[`+bitbucketPRFixture(1, "acme", "app")+`]}`)
	}), Credential{})

	_, _, err := client.ListOpenPRs(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"})
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("ListOpenPRs() error = %v, want ErrProtocol", err)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("off-host pagination reached transport: requests = %d, want 1", got)
	}
}

func TestBitbucketBranchTip(t *testing.T) {
	sha := sha40('f')
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2.0/repositories/acme/app/refs/branches/feature/x" {
			t.Errorf("path = %q", r.URL.Path)
		}
		writeJSON(w, http.StatusOK, fmt.Sprintf(`{"target":{"hash":%q}}`, sha))
	}), Credential{})

	got, err := client.BranchTip(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"}, "feature/x")
	if err != nil {
		t.Fatalf("BranchTip() error = %v", err)
	}
	if got != sha {
		t.Fatalf("BranchTip() = %q, want %q", got, sha)
	}
	requireProductionRequest(t, transport.snapshot()[0], bitbucketAPIHost)
}

func TestBitbucketAuthErrorIsSentinelAndRedacted(t *testing.T) {
	credential := bitbucketBasicCredential()
	encoded := base64.StdEncoding.EncodeToString([]byte(credential.Username + ":" + credential.Token))
	client, _ := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusUnauthorized, `{"error":{"message":"bad token bitbucket-secret-token Basic `+encoded+`"}}`)
	}), credential)

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"}, 45)
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("GetPR() error = %v, want ErrAuth", err)
	}
	if strings.Contains(err.Error(), credential.Token) || strings.Contains(err.Error(), encoded) {
		t.Fatalf("error leaked credential: %q", err.Error())
	}
}

func TestBitbucketNotFoundError(t *testing.T) {
	client, _ := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, `{"error":{"message":"not found"}}`)
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"}, 45)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetPR() error = %v, want ErrNotFound", err)
	}
	if !strings.Contains(err.Error(), "not found or no access") {
		t.Fatalf("GetPR() error text = %q", err.Error())
	}
}

func TestBitbucketDeletedForkIsClearError(t *testing.T) {
	client, _ := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, bitbucketPRFixtureWithSourceRepository(45, "forkws", "app", "null"))
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"}, 45)
	if !errors.Is(err, ErrDeletedFork) {
		t.Fatalf("GetPR() error = %v, want ErrDeletedFork", err)
	}
	if !strings.Contains(err.Error(), "source repository") || !strings.Contains(err.Error(), "deleted") {
		t.Fatalf("deleted fork error is not clear: %q", err.Error())
	}
}

func TestBitbucketIdentity(t *testing.T) {
	client, _ := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2.0/user" {
			t.Errorf("path = %q", r.URL.Path)
		}
		writeJSON(w, http.StatusOK, `{"display_name":"Alice A","nickname":"alice","account_id":"acct-1","uuid":"{uuid-1}"}`)
	}), bitbucketBasicCredential())

	identity, err := client.Identity(context.Background())
	if err != nil {
		t.Fatalf("Identity() error = %v", err)
	}
	if identity.Username != "alice" || identity.DisplayName != "Alice A" || identity.ID != "acct-1" {
		t.Fatalf("Identity() = %#v", identity)
	}
}

func TestBitbucketBearerIdentityDoesNotCallNetwork(t *testing.T) {
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("access-token identity reached transport")
		writeJSON(w, http.StatusOK, `{}`)
	}), Credential{Kind: CredentialBearer, Token: "access-token"})
	if _, err := client.Identity(context.Background()); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("Identity() error = %v, want ErrNoIdentity", err)
	}
	if got := len(transport.snapshot()); got != 0 {
		t.Fatalf("requests = %d, want 0", got)
	}
}

func TestBitbucketRejectsCrossHostHeadRepoSpoofing(t *testing.T) {
	body := strings.Replace(bitbucketPRFixture(45, "forkws", "app"), "https://bitbucket.org/forkws/app", "https://evil.example/forkws/app", 1)
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, body)
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"}, 45)
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("GetPR() error = %v, want ErrProtocol", err)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestBitbucketRejectsRedirect(t *testing.T) {
	client, transport := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/2.0/repositories/acme/app/pullrequests/45", http.StatusFound)
	}), Credential{})

	_, err := client.GetPR(context.Background(), RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"}, 45)
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("GetPR() error = %v, want ErrProtocol", err)
	}
	if got := len(transport.snapshot()); got != 1 {
		t.Fatalf("redirect was followed: requests = %d, want 1", got)
	}
}
