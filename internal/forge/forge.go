// Package forge provides clients for supported pull request hosts. They are
// read-only except for CommentWriter, which creates and edits one PR comment.
package forge

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// Host identifies a supported forge host.
type Host string

const (
	HostGitHub    Host = "github.com"
	HostBitbucket Host = "bitbucket.org"
)

var (
	ErrAuth          = errors.New("authentication failed")
	ErrNotFound      = errors.New("not found or no access")
	ErrNoIdentity    = errors.New("no identity available")
	ErrDeletedFork   = errors.New("pull request source repository is a deleted fork")
	ErrInvalidRemote = errors.New("unsupported or invalid git remote")
	ErrProtocol      = errors.New("forge protocol error")
)

// RepoRef is the canonical owner/name pair for a repository on a supported
// host. Owner is a GitHub owner or a Bitbucket workspace; Repo is the GitHub
// repository name or Bitbucket repository slug.
type RepoRef struct {
	Host  Host
	Owner string
	Repo  string
}

// Identity is the authenticated account identity, when the credential exposes
// one. ID is host-specific: numeric text for GitHub, an Atlassian account ID or
// UUID for Bitbucket.
type Identity struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name,omitempty"`
	ID          string `json:"id,omitempty"`
}

// Forge is the read-only pull request API used by PR scans.
type Forge interface {
	GetPR(ctx context.Context, repo RepoRef, number int) (PR, error)
	// ListOpenPRs skips open PRs that cannot be converted (for example a
	// deleted-fork source) and reports how many it skipped, so one hostile or
	// broken PR cannot hide the rest of the list.
	ListOpenPRs(ctx context.Context, repo RepoRef) (prs []PR, omitted int, err error)
	BranchTip(ctx context.Context, repo RepoRef, branch string) (string, error) // full SHA
	Identity(ctx context.Context) (Identity, error)                             // may return ErrNoIdentity
}

// RepositoryValidator is deliberately separate from identity: a credential
// can read a linked repository even when it exposes no user identity (for
// example a Bitbucket access token).
type RepositoryValidator interface {
	ValidateRepository(ctx context.Context, repo RepoRef) error
}

// PullRequestReadValidator is the minimum pull-request probe used when a
// credential's repository scope is not enough to prove PR read access.
// Implementations bound the read to one small page.
type PullRequestReadValidator interface {
	ValidatePullRequestRead(ctx context.Context, repo RepoRef) error
}

// PR is the host-neutral subset of pull request metadata needed for scanning,
// staleness checks, and inbox display.
type PR struct {
	Number             int
	Title, Author, URL string
	UpdatedAt          time.Time

	BaseBranch, HeadBranch, HeadSHA string // Bitbucket HeadSHA is 12 chars
	HeadRepo                        RepoRef
	FromFork                        bool
	RequestedReviewers              []string

	// AuthorID and RequestedReviewerIDs carry the host's immutable account
	// IDs (same form as Identity.ID); identity filters compare these, never
	// display names. Empty when the host omitted the ID.
	AuthorID             string
	RequestedReviewerIDs []string
}

// SHAMatches compares a full 40-character SHA with an API-supplied SHA. Full
// values must match exactly; abbreviated API values are trusted only from 12
// hexadecimal characters upward.
func SHAMatches(full, api string) bool {
	if len(full) != 40 || !isHex(full) {
		return false
	}
	if len(api) == 40 {
		return strings.EqualFold(full, api)
	}
	if len(api) < 12 || len(api) > 40 || !isHex(api) {
		return false
	}
	return strings.HasPrefix(strings.ToLower(full), strings.ToLower(api))
}

func isHex(value string) bool {
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return len(value) > 0
}

// ParseRemote parses a canonical GitHub.com or Bitbucket Cloud remote in its
// HTTPS, ssh://, or scp-like form. Enterprise hosts, other forge hosts,
// credentialed URLs, extra path components, queries and fragments are rejected.
func ParseRemote(raw string) (RepoRef, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return RepoRef{}, invalidRemote("empty remote")
	}
	if strings.IndexFunc(raw, unicode.IsSpace) >= 0 || strings.ContainsRune(raw, '\x00') {
		return RepoRef{}, invalidRemote("remote contains whitespace or a control character")
	}
	if strings.Contains(raw, "://") {
		return parseURLRemote(raw)
	}
	return parseSCPRemote(raw)
}

func parseURLRemote(raw string) (RepoRef, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Opaque != "" {
		return RepoRef{}, invalidRemote("remote is not a valid absolute URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "ssh" {
		return RepoRef{}, invalidRemote("remote scheme must be https or ssh")
	}
	host, ok := canonicalHost(u.Hostname())
	if !ok {
		return RepoRef{}, invalidRemote("host must be github.com or bitbucket.org")
	}
	if u.Port() != "" {
		return RepoRef{}, invalidRemote("explicit ports are not supported")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return RepoRef{}, invalidRemote("remote must not contain a query or fragment")
	}
	if u.User != nil {
		if scheme == "https" {
			return RepoRef{}, invalidRemote("HTTPS remotes must not contain userinfo")
		}
		if _, hasPassword := u.User.Password(); hasPassword || u.User.Username() != "git" {
			return RepoRef{}, invalidRemote("ssh remotes must use the git user without a password")
		}
	}
	owner, repo, err := splitRemotePath(u.Path, true)
	if err != nil {
		return RepoRef{}, err
	}
	return RepoRef{Host: host, Owner: owner, Repo: repo}, nil
}

func parseSCPRemote(raw string) (RepoRef, error) {
	colon := strings.IndexByte(raw, ':')
	if colon <= 0 {
		return RepoRef{}, invalidRemote("remote is not in a supported URL or scp form")
	}
	authority, path := raw[:colon], raw[colon+1:]
	user := ""
	hostPart := authority
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		user, hostPart = authority[:at], authority[at+1:]
	}
	if user != "" && user != "git" {
		return RepoRef{}, invalidRemote("scp remotes must use the git user")
	}
	host, ok := canonicalHost(hostPart)
	if !ok {
		return RepoRef{}, invalidRemote("host must be github.com or bitbucket.org")
	}
	owner, repo, err := splitRemotePath(path, false)
	if err != nil {
		return RepoRef{}, err
	}
	return RepoRef{Host: host, Owner: owner, Repo: repo}, nil
}

func canonicalHost(host string) (Host, bool) {
	switch strings.ToLower(host) {
	case string(HostGitHub):
		return HostGitHub, true
	case string(HostBitbucket):
		return HostBitbucket, true
	default:
		return "", false
	}
}

func splitRemotePath(path string, leadingSlash bool) (string, string, error) {
	if leadingSlash {
		if !strings.HasPrefix(path, "/") {
			return "", "", invalidRemote("remote path is invalid")
		}
		path = strings.TrimPrefix(path, "/")
	}
	if strings.HasPrefix(path, "/") {
		return "", "", invalidRemote("remote path has an empty owner segment")
	}
	if strings.HasSuffix(path, "/") {
		path = strings.TrimSuffix(path, "/")
		if strings.HasSuffix(path, "/") {
			return "", "", invalidRemote("remote path has trailing slashes")
		}
	}
	if path == "" || strings.Contains(path, "//") {
		return "", "", invalidRemote("remote path must have exactly owner and repository segments")
	}
	parts := strings.Split(path, "/")
	if len(parts) != 2 {
		return "", "", invalidRemote("remote path must have exactly owner and repository segments")
	}
	owner, repo := parts[0], parts[1]
	if len(repo) > len(".git") && strings.EqualFold(repo[len(repo)-len(".git"):], ".git") {
		repo = repo[:len(repo)-len(".git")]
	}
	if err := validatePathSegment("owner", owner); err != nil {
		return "", "", invalidRemote("%v", err)
	}
	if err := validatePathSegment("repository", repo); err != nil {
		return "", "", invalidRemote("%v", err)
	}
	return owner, repo, nil
}

func validatePathSegment(kind, value string) error {
	if value == "" {
		return fmt.Errorf("%s segment is empty", kind)
	}
	if value == "." || value == ".." {
		return fmt.Errorf("%s segment %q is not allowed", kind, value)
	}
	if strings.ContainsAny(value, `/\\?#`) {
		return fmt.Errorf("%s segment contains a path or URL separator", kind)
	}
	for _, r := range value {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("%s segment contains whitespace or a control character", kind)
		}
	}
	return nil
}

func invalidRemote(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidRemote, fmt.Sprintf(format, args...))
}

// validateRepoRef checks the trust-boundary path segments before they are put
// into an API URL. Host matching is case-insensitive because DNS names are;
// the outbound origin remains the canonical lowercase API host.
func validateRepoRef(repo RepoRef, host Host) error {
	if !strings.EqualFold(string(repo.Host), string(host)) {
		return fmt.Errorf("repository host %q does not match client host %q", repo.Host, host)
	}
	if err := validatePathSegment("owner", repo.Owner); err != nil {
		return err
	}
	return validatePathSegment("repository", repo.Repo)
}

func sameRepo(a, b RepoRef) bool {
	return strings.EqualFold(string(a.Host), string(b.Host)) &&
		strings.EqualFold(a.Owner, b.Owner) &&
		strings.EqualFold(a.Repo, b.Repo)
}

func splitFullRepoName(full string) (string, string, error) {
	parts := strings.Split(full, "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("repository full name must have exactly owner and repository segments")
	}
	return parts[0], parts[1], nil
}

func validateRepoWebURL(raw, host, owner, repo string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil {
		return fmt.Errorf("head repository link is invalid")
	}
	if u.Scheme != "https" || !strings.EqualFold(u.Host, host) {
		return fmt.Errorf("head repository link points outside the supported host")
	}
	path := strings.Trim(u.Path, "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || !strings.EqualFold(parts[0], owner) || !strings.EqualFold(parts[1], repo) {
		return fmt.Errorf("head repository link does not match its repository identity")
	}
	return nil
}

// validateRefName applies git's refname rules relevant to placing a branch in
// a URL path. It is deliberately conservative: a valid branch rejected here is
// safer than a hostile branch changing the meaning of an API path.
func validateRefName(name string) error {
	if name == "" {
		return fmt.Errorf("branch name is empty")
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.Contains(name, "//") {
		return fmt.Errorf("branch name has an empty path segment")
	}
	if strings.Contains(name, "..") || strings.Contains(name, "@{") || strings.HasSuffix(name, ".lock") {
		return fmt.Errorf("branch name %q is not a valid git ref", name)
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("branch name has an invalid path segment")
		}
		if strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, ".lock") {
			return fmt.Errorf("branch name has an invalid path segment")
		}
		if strings.ContainsAny(segment, " ~^:?*[\\") {
			return fmt.Errorf("branch name contains a forbidden git ref character")
		}
		for _, r := range segment {
			if unicode.IsControl(r) {
				return fmt.Errorf("branch name contains a control character")
			}
		}
	}
	return nil
}

// escapeSlashedPath escapes every segment while preserving git ref slashes,
// which both providers treat as part of the branch/ref path parameter.
func escapeSlashedPath(value string) string {
	parts := strings.Split(value, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}
