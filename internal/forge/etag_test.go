package forge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

// TestGitHubListETagCache: a repeat list sends If-None-Match per page and a
// 304 reuses the cached page and its Link header; another credential never
// revalidates against (or reads) the first credential's entry.
func TestGitHubListETagCache(t *testing.T) {
	var mu sync.Mutex
	var conditional []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		etag := `"p` + page + `"`
		mu.Lock()
		conditional = append(conditional, r.Header.Get("If-None-Match"))
		mu.Unlock()
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		if page == "" {
			w.Header().Set("Link", "<https://api.github.com/repos/acme/app/pulls?state=open&per_page=50&page=2>; rel=\"next\"")
			writeJSON(w, http.StatusOK, "["+githubPRFixture(1, "acme", "app")+"]")
			return
		}
		writeJSON(w, http.StatusOK, "["+githubPRFixture(2, "acme", "app")+"]")
	}))
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	cache := NewETagCache()
	client := func(token string) Forge {
		transport := &rewriteTransport{targetScheme: target.Scheme, targetHost: target.Host, base: http.DefaultTransport}
		f, err := NewGitHub(ClientConfig{Credential: Credential{Kind: CredentialBearer, Token: token}, HTTPClient: &http.Client{Transport: transport, Timeout: 5 * time.Second}, ETags: cache})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	repo := RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}
	alice := client("alice-token")
	for round := 0; round < 2; round++ {
		prs, _, err := alice.ListOpenPRs(context.Background(), repo)
		if err != nil || len(prs) != 2 || prs[0].Number != 1 || prs[1].Number != 2 {
			t.Fatalf("round %d: prs=%+v err=%v", round, prs, err)
		}
	}
	if _, _, err := client("bob-token").ListOpenPRs(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	want := []string{"", "", `"p"`, `"p2"`, "", ""}
	if len(conditional) != len(want) {
		t.Fatalf("If-None-Match sequence = %q, want %q", conditional, want)
	}
	for i := range want {
		if conditional[i] != want[i] {
			t.Fatalf("If-None-Match sequence = %q, want %q", conditional, want)
		}
	}
}
