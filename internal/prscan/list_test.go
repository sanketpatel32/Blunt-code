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
	listErr     error
	identity    forge.Identity
	identityErr error
	listCalls   int
}

func (f *listForge) ListOpenPRs(context.Context, forge.RepoRef) ([]forge.PR, error) {
	f.listCalls++
	return f.prs, f.listErr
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
			{Number: 1, Author: "Alice", RequestedReviewers: []string{"bob"}},
			{Number: 2, Author: "bob", RequestedReviewers: []string{"ALICE"}},
			{Number: 3, Author: "carol"},
		},
		identity: forge.Identity{Username: "alice"},
	}
	svc := listService(fakeResolver{host: forge.HostGitHub}, ff)
	work := core.Workspace{RootPath: t.TempDir()}
	for filter, want := range map[string][]int{"": {1, 2, 3}, FilterMine: {1}, FilterReview: {2}} {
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
		if list.Repository != "github.com/acme/app" {
			t.Fatalf("repository = %q", list.Repository)
		}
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
