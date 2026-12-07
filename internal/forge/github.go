package forge

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type githubClient struct {
	api *apiClient
}

// NewGitHub constructs a read-only GitHub.com client. Token credentials use
// the Bearer wire format; credential discovery belongs to P2.
func NewGitHub(cfg ClientConfig) (Forge, error) {
	api, err := newAPIClient(HostGitHub, cfg)
	if err != nil {
		return nil, err
	}
	return &githubClient{api: api}, nil
}

func (c *githubClient) GetPR(ctx context.Context, repo RepoRef, number int) (PR, error) {
	if number <= 0 {
		return PR{}, fmt.Errorf("pull request number must be positive")
	}
	path, err := c.repoPath(repo)
	if err != nil {
		return PR{}, err
	}
	var raw githubPR
	_, err = c.api.getJSON(ctx, "get pull request", c.api.apiURL(path+"/pulls/"+strconv.Itoa(number)), &raw)
	if err != nil {
		return PR{}, err
	}
	pr, err := c.convertPR(raw, repo)
	if err != nil {
		return PR{}, err
	}
	if pr.Number != number {
		return PR{}, c.api.protocolError("get pull request", "response pull request number does not match the request")
	}
	return pr, nil
}

func (c *githubClient) ListOpenPRs(ctx context.Context, repo RepoRef) ([]PR, int, error) {
	path, err := c.repoPath(repo)
	if err != nil {
		return nil, 0, err
	}
	query := url.Values{}
	query.Set("state", "open")
	query.Set("per_page", "50")
	nextURL := c.api.apiURL(path+"/pulls") + "?" + query.Encode()
	var out []PR
	omitted := 0
	for nextURL != "" {
		var page []githubPR
		header, err := c.api.getJSONCached(ctx, "list pull requests", nextURL, &page)
		if err != nil {
			return nil, 0, err
		}
		for _, raw := range page {
			pr, err := c.convertPR(raw, repo)
			if err != nil {
				omitted++
				continue
			}
			out = append(out, pr)
		}
		nextURL, err = parseGitHubNextLink(header.Get("Link"))
		if err != nil {
			return nil, 0, c.api.protocolError("list pull requests", err.Error())
		}
	}
	return out, omitted, nil
}

func (c *githubClient) BranchTip(ctx context.Context, repo RepoRef, branch string) (string, error) {
	if err := validateRefName(branch); err != nil {
		return "", err
	}
	path, err := c.repoPath(repo)
	if err != nil {
		return "", err
	}
	var raw struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	_, err = c.api.getJSON(ctx, "branch tip", c.api.apiURL(path+"/git/ref/heads/"+escapeSlashedPath(branch)), &raw)
	if err != nil {
		return "", err
	}
	if len(raw.Object.SHA) != 40 || !isHex(raw.Object.SHA) {
		return "", c.api.protocolError("branch tip", "response object SHA is not a full hexadecimal SHA")
	}
	return raw.Object.SHA, nil
}

// ValidateRepository performs the repository access check required before a
// credential is trusted for PR work. It does not call /user: identity is a
// separate optional capability.
func (c *githubClient) ValidateRepository(ctx context.Context, repo RepoRef) error {
	path, err := c.repoPath(repo)
	if err != nil {
		return err
	}
	var raw struct {
		FullName string `json:"full_name"`
	}
	_, err = c.api.getJSON(ctx, "validate repository", c.api.apiURL(path), &raw)
	if err != nil {
		return err
	}
	owner, name, err := splitFullRepoName(raw.FullName)
	if err != nil || !strings.EqualFold(owner, repo.Owner) || !strings.EqualFold(name, repo.Repo) {
		return c.api.protocolError("validate repository", "response repository does not match the requested repository")
	}
	return nil
}

func (c *githubClient) Identity(ctx context.Context) (Identity, error) {
	if c.api.credential.Kind == CredentialAnonymous {
		return Identity{}, &Error{Host: HostGitHub, Op: "identity", Err: ErrNoIdentity, Message: ErrNoIdentity.Error()}
	}
	var raw struct {
		Login string `json:"login"`
		Name  string `json:"name"`
		ID    int64  `json:"id"`
	}
	_, err := c.api.getJSON(ctx, "identity", c.api.apiURL("/user"), &raw)
	if err != nil {
		return Identity{}, err
	}
	if raw.Login == "" {
		return Identity{}, c.api.protocolError("identity", "response did not include a login")
	}
	return Identity{Username: raw.Login, DisplayName: raw.Name, ID: githubUser{ID: raw.ID}.idString()}, nil
}

func (c *githubClient) repoPath(repo RepoRef) (string, error) {
	if err := validateRepoRef(repo, HostGitHub); err != nil {
		return "", err
	}
	return "/repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Repo), nil
}

type githubUser struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
}

func (u githubUser) idString() string {
	if u.ID == 0 {
		return ""
	}
	return strconv.FormatInt(u.ID, 10)
}

type githubRepo struct {
	Name     string     `json:"name"`
	FullName string     `json:"full_name"`
	HTMLURL  string     `json:"html_url"`
	Owner    githubUser `json:"owner"`
}

type githubPR struct {
	Number    int         `json:"number"`
	Title     string      `json:"title"`
	User      *githubUser `json:"user"`
	HTMLURL   string      `json:"html_url"`
	UpdatedAt time.Time   `json:"updated_at"`
	Base      struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Head struct {
		Ref  string      `json:"ref"`
		SHA  string      `json:"sha"`
		Repo *githubRepo `json:"repo"`
	} `json:"head"`
	RequestedReviewers []githubUser `json:"requested_reviewers"`
}

func (c *githubClient) convertPR(raw githubPR, baseRepo RepoRef) (PR, error) {
	if raw.Head.Repo == nil {
		return PR{}, &Error{Host: HostGitHub, Op: "read pull request", Err: ErrDeletedFork, Message: ErrDeletedFork.Error()}
	}
	headRepo, err := githubHeadRepo(raw.Head.Repo)
	if err != nil {
		return PR{}, c.api.protocolError("read pull request", err.Error())
	}
	if raw.Base.Ref == "" || raw.Head.Ref == "" {
		return PR{}, c.api.protocolError("read pull request", "response is missing a base or head branch")
	}
	if err := validateRefName(raw.Base.Ref); err != nil {
		return PR{}, c.api.protocolError("read pull request", "base branch is not a valid git ref")
	}
	if err := validateRefName(raw.Head.Ref); err != nil {
		return PR{}, c.api.protocolError("read pull request", "head branch is not a valid git ref")
	}
	if len(raw.Head.SHA) != 40 || !isHex(raw.Head.SHA) {
		return PR{}, c.api.protocolError("read pull request", "head SHA is not a full hexadecimal SHA")
	}
	author, authorID := "", ""
	if raw.User != nil {
		author, authorID = raw.User.Login, raw.User.idString()
	}
	reviewers := make([]string, 0, len(raw.RequestedReviewers))
	reviewerIDs := make([]string, 0, len(raw.RequestedReviewers))
	for _, reviewer := range raw.RequestedReviewers {
		if reviewer.Login != "" {
			reviewers = append(reviewers, reviewer.Login)
		}
		if id := reviewer.idString(); id != "" {
			reviewerIDs = append(reviewerIDs, id)
		}
	}
	return PR{
		Number:             raw.Number,
		Title:              raw.Title,
		Author:             author,
		URL:                raw.HTMLURL,
		UpdatedAt:          raw.UpdatedAt,
		BaseBranch:         raw.Base.Ref,
		HeadBranch:         raw.Head.Ref,
		HeadSHA:            raw.Head.SHA,
		HeadRepo:           headRepo,
		FromFork:           !sameRepo(headRepo, baseRepo),
		RequestedReviewers: reviewers,

		AuthorID:             authorID,
		RequestedReviewerIDs: reviewerIDs,
	}, nil
}

func githubHeadRepo(raw *githubRepo) (RepoRef, error) {
	owner, repo := raw.Owner.Login, raw.Name
	if raw.FullName != "" {
		fullOwner, fullRepo, err := splitFullRepoName(raw.FullName)
		if err != nil {
			return RepoRef{}, err
		}
		if owner != "" && !strings.EqualFold(owner, fullOwner) {
			return RepoRef{}, fmt.Errorf("head repository owner fields disagree")
		}
		if repo != "" && !strings.EqualFold(repo, fullRepo) {
			return RepoRef{}, fmt.Errorf("head repository name fields disagree")
		}
		owner, repo = fullOwner, fullRepo
	}
	if owner == "" || repo == "" {
		return RepoRef{}, fmt.Errorf("head repository is missing owner or name")
	}
	if err := validatePathSegment("owner", owner); err != nil {
		return RepoRef{}, err
	}
	if err := validatePathSegment("repository", repo); err != nil {
		return RepoRef{}, err
	}
	if err := validateRepoWebURL(raw.HTMLURL, string(HostGitHub), owner, repo); err != nil {
		return RepoRef{}, err
	}
	return RepoRef{Host: HostGitHub, Owner: owner, Repo: repo}, nil
}

func parseGitHubNextLink(header string) (string, error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return "", nil
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "<") {
			continue
		}
		end := strings.IndexByte(part, '>')
		if end < 0 {
			if strings.Contains(part, `rel="next"`) {
				return "", fmt.Errorf("malformed pagination link")
			}
			continue
		}
		target := part[1:end]
		params := part[end+1:]
		if strings.Contains(params, `rel="next"`) {
			if target == "" {
				return "", fmt.Errorf("empty pagination link")
			}
			return target, nil
		}
	}
	return "", nil
}
