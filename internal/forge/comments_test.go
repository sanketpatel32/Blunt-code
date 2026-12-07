package forge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestGitHubCommentWrites(t *testing.T) {
	var bodies []string
	client, transport := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var in struct{ Body string }
		_ = json.Unmarshal(raw, &in)
		bodies = append(bodies, in.Body)
		switch r.Method + " " + r.URL.Path {
		case "POST /repos/acme/app/issues/7/comments":
			if r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("content type = %q", r.Header.Get("Content-Type"))
			}
			writeJSON(w, http.StatusCreated, `{"id": 55, "body": "x", "user": {"login": "me", "id": 9}}`)
		case "PATCH /repos/acme/app/issues/comments/55":
			writeJSON(w, http.StatusOK, `{"id": 55, "body": "y", "user": {"login": "me", "id": 9}}`)
		case "GET /repos/acme/app/issues/7/comments":
			if r.URL.Query().Get("page") == "" {
				w.Header().Set("Link", `<https://api.github.com/repos/acme/app/issues/7/comments?per_page=100&page=2>; rel="next"`)
				writeJSON(w, http.StatusOK, `[{"id": 1, "body": "a", "user": {"id": 2}}]`)
				return
			}
			writeJSON(w, http.StatusOK, `[{"id": 55, "body": "b", "user": {"id": 9}}]`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}), Credential{Kind: CredentialBearer, Token: "tok"})
	writer := client.(CommentWriter)
	repo := RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}
	ctx := context.Background()
	created, err := writer.CreatePRComment(ctx, repo, 7, "hello")
	if err != nil || created.ID != "55" || created.AuthorID != "9" {
		t.Fatalf("create = %#v, %v", created, err)
	}
	if _, err := writer.UpdatePRComment(ctx, repo, 7, "55", "again"); err != nil {
		t.Fatal(err)
	}
	comments, err := writer.ListPRComments(ctx, repo, 7)
	if err != nil || len(comments) != 2 || comments[1].ID != "55" {
		t.Fatalf("list = %#v, %v", comments, err)
	}
	if bodies[0] != "hello" || bodies[1] != "again" {
		t.Fatalf("bodies = %q", bodies)
	}
	for _, req := range transport.snapshot() {
		requireProductionRequest(t, req, gitHubAPIHost)
	}
	if _, err := writer.UpdatePRComment(ctx, repo, 7, "55/../../x", "z"); err == nil {
		t.Fatal("non-numeric comment ID was accepted")
	}
}

func TestBitbucketCommentWritesSkipInlineRepliesAndDeleted(t *testing.T) {
	client, _ := newTestForge(t, HostBitbucket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "POST /2.0/repositories/acme/app/pullrequests/7/comments":
			if string(raw) != `{"content":{"raw":"hello"}}` {
				t.Errorf("body = %s", raw)
			}
			writeJSON(w, http.StatusCreated, `{"id": 31, "content": {"raw": "hello"}, "user": {"account_id": "acct-me"}}`)
		case "PUT /2.0/repositories/acme/app/pullrequests/7/comments/31":
			writeJSON(w, http.StatusOK, `{"id": 31, "content": {"raw": "again"}, "user": {"account_id": "acct-me"}}`)
		case "GET /2.0/repositories/acme/app/pullrequests/7/comments":
			writeJSON(w, http.StatusOK, `{"values": [
				{"id": 1, "content": {"raw": "inline"}, "inline": {"path": "a"}},
				{"id": 2, "content": {"raw": "reply"}, "parent": {"id": 1}},
				{"id": 3, "deleted": true, "content": {"raw": ""}},
				{"id": 31, "content": {"raw": "top"}, "user": {"account_id": "acct-me"}}
			]}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}), Credential{Kind: CredentialBearer, Token: "tok"})
	writer := client.(CommentWriter)
	repo := RepoRef{Host: HostBitbucket, Owner: "acme", Repo: "app"}
	ctx := context.Background()
	created, err := writer.CreatePRComment(ctx, repo, 7, "hello")
	if err != nil || created.ID != "31" || created.AuthorID != "acct-me" {
		t.Fatalf("create = %#v, %v", created, err)
	}
	if _, err := writer.UpdatePRComment(ctx, repo, 7, "31", "again"); err != nil {
		t.Fatal(err)
	}
	comments, err := writer.ListPRComments(ctx, repo, 7)
	if err != nil || len(comments) != 1 || comments[0].ID != "31" {
		t.Fatalf("list = %#v, %v", comments, err)
	}
}

func TestCommentCreateIsNeverRetried(t *testing.T) {
	var calls atomic.Int32
	client, _ := newTestForge(t, HostGitHub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "0")
		writeJSON(w, http.StatusServiceUnavailable, `{"message":"busy"}`)
	}), Credential{Kind: CredentialBearer, Token: "tok"})
	_, err := client.(CommentWriter).CreatePRComment(context.Background(), RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}, 7, "x")
	if err == nil || calls.Load() != 1 {
		t.Fatalf("calls = %d, err = %v; a POST must not be retried", calls.Load(), err)
	}
	if !WriteOutcomeUnknown(err) {
		t.Fatal("a 503 on create must count as an unknown outcome")
	}
}

func TestWriteOutcomeUnknown(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{nil, false},
		{&Error{StatusCode: 403}, false},
		{&Error{StatusCode: 422}, false},
		{&Error{StatusCode: 408}, true},
		{&Error{StatusCode: 502}, true},
		{&Error{StatusCode: 201, Err: ErrProtocol}, true},
		{&Error{Err: context.DeadlineExceeded}, true},
		{errors.New("connection reset"), true},
	}
	for _, tc := range cases {
		if got := WriteOutcomeUnknown(tc.err); got != tc.want {
			t.Errorf("WriteOutcomeUnknown(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}
