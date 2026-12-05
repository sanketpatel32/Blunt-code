package forge

import (
	"errors"
	"testing"
)

func TestParseRemoteValidForms(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  RepoRef
	}{
		{"github https", "https://github.com/acme/app", RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}},
		{"github https dot git", "https://github.com/acme/app.git", RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}},
		{"github https trailing slash", "https://github.com/acme/app/", RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}},
		{"github ssh", "ssh://git@github.com/acme/app.git", RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}},
		{"github scp", "git@github.com:acme/app.git", RepoRef{Host: HostGitHub, Owner: "acme", Repo: "app"}},
		{"bitbucket https", "https://bitbucket.org/team/api", RepoRef{Host: HostBitbucket, Owner: "team", Repo: "api"}},
		{"bitbucket https dot git", "https://bitbucket.org/team/api.git", RepoRef{Host: HostBitbucket, Owner: "team", Repo: "api"}},
		{"bitbucket ssh", "ssh://git@bitbucket.org/team/api.git", RepoRef{Host: HostBitbucket, Owner: "team", Repo: "api"}},
		{"bitbucket scp", "git@bitbucket.org:team/api.git", RepoRef{Host: HostBitbucket, Owner: "team", Repo: "api"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRemote(tc.input)
			if err != nil {
				t.Fatalf("ParseRemote() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParseRemote() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestParseRemoteRejectsUnsupportedAndUnsafeForms(t *testing.T) {
	cases := []string{
		"",
		"https://gitlab.com/acme/app",
		"https://github.example.com/acme/app",
		"http://github.com/acme/app",
		"https://user:pass@github.com/acme/app",
		"https://github.com/acme/app/issues/1",
		"https://github.com/acme/app?x=1",
		"https://github.com/acme/app#fragment",
		"https://github.com/acme//app",
		"https://github.com/acme/../app",
		"https://github.com/acme/%2e%2e",
		"ssh://git@github.com:2222/acme/app",
		"ssh://evil@github.com/acme/app",
		"git@github.com:acme/app/extra",
		"git@bitbucket.org:team/",
		"github.com/acme/app",
	}
	for _, input := range cases {
		t.Run(input, func(t *testing.T) {
			if _, err := ParseRemote(input); !errors.Is(err, ErrInvalidRemote) {
				t.Fatalf("ParseRemote() error = %v, want ErrInvalidRemote", err)
			}
		})
	}
}

func TestSHAMatches(t *testing.T) {
	full := "0123456789abcdef0123456789abcdef01234567"
	cases := []struct {
		name string
		full string
		api  string
		want bool
	}{
		{"exact", full, full, true},
		{"exact case insensitive", full, "0123456789ABCDEF0123456789abcdef01234567", true},
		{"12 prefix", full, full[:12], true},
		{"39 prefix", full, full[:39], true},
		{"11 prefix", full, full[:11], false},
		{"mismatch", full, "0123456789abcdef0123456789abcdef01234568", false},
		{"prefix mismatch", full, "ffff56789abc", false},
		{"too long", full, full + "0", false},
		{"non hex", full, "zzzzzzzzzzzz", false},
		{"short full", full[:39], full[:39], false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SHAMatches(tc.full, tc.api); got != tc.want {
				t.Fatalf("SHAMatches(%q, %q) = %v, want %v", tc.full, tc.api, got, tc.want)
			}
		})
	}
}
