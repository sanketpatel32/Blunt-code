package forge

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ParsePRURL parses the canonical browser URL for one pull request. Only the
// exact GitHub /pull/<n> and Bitbucket /pull-requests/<n> shapes are accepted;
// query strings, fragments, credentials, trailing subpaths, enterprise hosts,
// and non-HTTPS schemes are rejected.
func ParsePRURL(raw string) (RepoRef, int, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return RepoRef{}, 0, fmt.Errorf("pull request must be a canonical HTTPS GitHub or Bitbucket URL")
	}
	host := Host(strings.ToLower(u.Hostname()))
	if (host != HostGitHub && host != HostBitbucket) || u.Port() != "" {
		return RepoRef{}, 0, fmt.Errorf("pull request host must be github.com or bitbucket.org")
	}
	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	if len(parts) != 4 {
		return RepoRef{}, 0, fmt.Errorf("pull request URL must identify exactly one pull request")
	}
	marker := "pull"
	if host == HostBitbucket {
		marker = "pull-requests"
	}
	if parts[2] != marker {
		return RepoRef{}, 0, fmt.Errorf("pull request URL path is not a supported PR path")
	}
	owner, err := url.PathUnescape(parts[0])
	if err != nil {
		return RepoRef{}, 0, fmt.Errorf("pull request owner is invalid")
	}
	name, err := url.PathUnescape(parts[1])
	if err != nil {
		return RepoRef{}, 0, fmt.Errorf("pull request repository is invalid")
	}
	repo := RepoRef{Host: host, Owner: owner, Repo: name}
	if err := validatePathSegment("owner", repo.Owner); err != nil {
		return RepoRef{}, 0, err
	}
	if err := validatePathSegment("repository", repo.Repo); err != nil {
		return RepoRef{}, 0, err
	}
	number, err := strconv.Atoi(parts[3])
	if err != nil || number <= 0 {
		return RepoRef{}, 0, fmt.Errorf("pull request number is invalid")
	}
	return repo, number, nil
}
