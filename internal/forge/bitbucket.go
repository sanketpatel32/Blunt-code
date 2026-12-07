package forge

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type bitbucketClient struct {
	api *apiClient
}

// NewBitbucket constructs a read-only Bitbucket Cloud client. User API tokens
// use Basic email/token authentication; repository, project and workspace
// access tokens use Bearer authentication. Credential discovery belongs to P2.
func NewBitbucket(cfg ClientConfig) (Forge, error) {
	api, err := newAPIClient(HostBitbucket, cfg)
	if err != nil {
		return nil, err
	}
	return &bitbucketClient{api: api}, nil
}

func (c *bitbucketClient) GetPR(ctx context.Context, repo RepoRef, number int) (PR, error) {
	if number <= 0 {
		return PR{}, fmt.Errorf("pull request number must be positive")
	}
	path, err := c.repoPath(repo)
	if err != nil {
		return PR{}, err
	}
	var raw bitbucketPR
	_, err = c.api.getJSON(ctx, "get pull request", c.api.apiURL(path+"/pullrequests/"+strconv.Itoa(number)), &raw)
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

func (c *bitbucketClient) ListOpenPRs(ctx context.Context, repo RepoRef) ([]PR, int, error) {
	path, err := c.repoPath(repo)
	if err != nil {
		return nil, 0, err
	}
	query := url.Values{}
	query.Set("state", "OPEN")
	query.Set("fields", "+values.reviewers")
	nextURL := c.api.apiURL(path+"/pullrequests") + "?" + query.Encode()
	var out []PR
	omitted := 0
	for nextURL != "" {
		var page struct {
			Values []bitbucketPR `json:"values"`
			Next   string        `json:"next"`
		}
		_, err := c.api.getJSON(ctx, "list pull requests", nextURL, &page)
		if err != nil {
			return nil, 0, err
		}
		for _, raw := range page.Values {
			pr, err := c.convertPR(raw, repo)
			if err != nil {
				omitted++
				continue
			}
			out = append(out, pr)
		}
		nextURL = page.Next
	}
	return out, omitted, nil
}

func (c *bitbucketClient) BranchTip(ctx context.Context, repo RepoRef, branch string) (string, error) {
	if err := validateRefName(branch); err != nil {
		return "", err
	}
	path, err := c.repoPath(repo)
	if err != nil {
		return "", err
	}
	var raw struct {
		Target struct {
			Hash string `json:"hash"`
		} `json:"target"`
	}
	_, err = c.api.getJSON(ctx, "branch tip", c.api.apiURL(path+"/refs/branches/"+escapeSlashedPath(branch)), &raw)
	if err != nil {
		return "", err
	}
	if len(raw.Target.Hash) != 40 || !isHex(raw.Target.Hash) {
		return "", c.api.protocolError("branch tip", "response target hash is not a full hexadecimal SHA")
	}
	return raw.Target.Hash, nil
}

// ValidateRepository performs the repository access check required before a
// credential is trusted for PR work. It does not call /2.0/user: identity is
// optional and is unavailable for access tokens by design.
func (c *bitbucketClient) ValidateRepository(ctx context.Context, repo RepoRef) error {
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

// ValidatePullRequestRead proves pull-request read scope with one bounded
// open-PR page. It deliberately does not call /2.0/user: identity is optional
// and unrelated to repository or pull-request access.
func (c *bitbucketClient) ValidatePullRequestRead(ctx context.Context, repo RepoRef) error {
	path, err := c.repoPath(repo)
	if err != nil {
		return err
	}
	query := url.Values{}
	query.Set("state", "OPEN")
	query.Set("pagelen", "1")
	var page struct {
		Values []any `json:"values"`
	}
	_, err = c.api.getJSON(ctx, "validate pull request read", c.api.apiURL(path+"/pullrequests")+"?"+query.Encode(), &page)
	if err != nil {
		return err
	}
	if page.Values == nil {
		return c.api.protocolError("validate pull request read", "response did not include a values page")
	}
	return nil
}

func (c *bitbucketClient) Identity(ctx context.Context) (Identity, error) {
	if c.api.credential.Kind != CredentialBasic {
		return Identity{}, &Error{Host: HostBitbucket, Op: "identity", Err: ErrNoIdentity, Message: "access tokens and anonymous access do not expose a user identity"}
	}
	var raw struct {
		DisplayName string `json:"display_name"`
		Nickname    string `json:"nickname"`
		Username    string `json:"username"`
		UUID        string `json:"uuid"`
		AccountID   string `json:"account_id"`
	}
	_, err := c.api.getJSON(ctx, "identity", c.api.apiURL("/2.0/user"), &raw)
	if err != nil {
		var forgeErr *Error
		if errors.As(err, &forgeErr) && forgeErr.StatusCode == 403 {
			return Identity{}, &Error{Host: HostBitbucket, Op: "identity", Err: ErrNoIdentity, Message: "credential is valid but does not expose a user identity"}
		}
		return Identity{}, err
	}
	username := firstNonEmpty(raw.Nickname, raw.Username, raw.DisplayName)
	if username == "" {
		return Identity{}, c.api.protocolError("identity", "response did not include a usable account name")
	}
	return Identity{Username: username, DisplayName: raw.DisplayName, ID: bitbucketAccountID(bitbucketAccount{AccountID: raw.AccountID, UUID: raw.UUID})}, nil
}

func (c *bitbucketClient) repoPath(repo RepoRef) (string, error) {
	if err := validateRepoRef(repo, HostBitbucket); err != nil {
		return "", err
	}
	return "/2.0/repositories/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Repo), nil
}

type bitbucketLink struct {
	Href string `json:"href"`
}

type bitbucketAccount struct {
	DisplayName string `json:"display_name"`
	Nickname    string `json:"nickname"`
	Username    string `json:"username"`
	UUID        string `json:"uuid"`
	AccountID   string `json:"account_id"`
}

type bitbucketRepository struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Links    struct {
		HTML bitbucketLink `json:"html"`
	} `json:"links"`
}

type bitbucketEndpoint struct {
	Repository *bitbucketRepository `json:"repository"`
	Branch     struct {
		Name string `json:"name"`
	} `json:"branch"`
	Commit struct {
		Hash string `json:"hash"`
	} `json:"commit"`
}

type bitbucketPR struct {
	ID     int              `json:"id"`
	Title  string           `json:"title"`
	Author bitbucketAccount `json:"author"`
	Links  struct {
		HTML bitbucketLink `json:"html"`
	} `json:"links"`
	UpdatedAt   time.Time          `json:"updated_on"`
	Source      bitbucketEndpoint  `json:"source"`
	Destination bitbucketEndpoint  `json:"destination"`
	Reviewers   []bitbucketAccount `json:"reviewers"`
}

func (c *bitbucketClient) convertPR(raw bitbucketPR, baseRepo RepoRef) (PR, error) {
	if raw.Source.Repository == nil {
		return PR{}, &Error{Host: HostBitbucket, Op: "read pull request", Err: ErrDeletedFork, Message: ErrDeletedFork.Error()}
	}
	headRepo, err := bitbucketHeadRepo(raw.Source.Repository)
	if err != nil {
		return PR{}, c.api.protocolError("read pull request", err.Error())
	}
	if raw.Destination.Branch.Name == "" || raw.Source.Branch.Name == "" {
		return PR{}, c.api.protocolError("read pull request", "response is missing a destination or source branch")
	}
	if err := validateRefName(raw.Destination.Branch.Name); err != nil {
		return PR{}, c.api.protocolError("read pull request", "destination branch is not a valid git ref")
	}
	if err := validateRefName(raw.Source.Branch.Name); err != nil {
		return PR{}, c.api.protocolError("read pull request", "source branch is not a valid git ref")
	}
	if len(raw.Source.Commit.Hash) < 12 || len(raw.Source.Commit.Hash) > 40 || !isHex(raw.Source.Commit.Hash) {
		return PR{}, c.api.protocolError("read pull request", "source commit hash is not a hexadecimal SHA of at least 12 characters")
	}
	reviewers := make([]string, 0, len(raw.Reviewers))
	reviewerIDs := make([]string, 0, len(raw.Reviewers))
	for _, reviewer := range raw.Reviewers {
		if name := bitbucketAccountName(reviewer); name != "" {
			reviewers = append(reviewers, name)
		}
		if id := bitbucketAccountID(reviewer); id != "" {
			reviewerIDs = append(reviewerIDs, id)
		}
	}
	return PR{
		Number:             raw.ID,
		Title:              raw.Title,
		Author:             bitbucketAccountName(raw.Author),
		URL:                raw.Links.HTML.Href,
		UpdatedAt:          raw.UpdatedAt,
		BaseBranch:         raw.Destination.Branch.Name,
		HeadBranch:         raw.Source.Branch.Name,
		HeadSHA:            raw.Source.Commit.Hash,
		HeadRepo:           headRepo,
		FromFork:           !sameRepo(headRepo, baseRepo),
		RequestedReviewers: reviewers,

		AuthorID:             bitbucketAccountID(raw.Author),
		RequestedReviewerIDs: reviewerIDs,
	}, nil
}

func bitbucketHeadRepo(raw *bitbucketRepository) (RepoRef, error) {
	if raw.FullName == "" {
		return RepoRef{}, fmt.Errorf("source repository is missing its full name")
	}
	owner, repo, err := splitFullRepoName(raw.FullName)
	if err != nil {
		return RepoRef{}, err
	}
	if raw.Name != "" && !strings.EqualFold(raw.Name, repo) {
		return RepoRef{}, fmt.Errorf("source repository name fields disagree")
	}
	if err := validatePathSegment("owner", owner); err != nil {
		return RepoRef{}, err
	}
	if err := validatePathSegment("repository", repo); err != nil {
		return RepoRef{}, err
	}
	if err := validateRepoWebURL(raw.Links.HTML.Href, string(HostBitbucket), owner, repo); err != nil {
		return RepoRef{}, err
	}
	return RepoRef{Host: HostBitbucket, Owner: owner, Repo: repo}, nil
}

func bitbucketAccountName(account bitbucketAccount) string {
	return firstNonEmpty(account.Nickname, account.Username, account.DisplayName, account.UUID, account.AccountID)
}

// bitbucketAccountID must stay in step with Identity: both prefer the
// Atlassian account_id and fall back to the account UUID.
func bitbucketAccountID(account bitbucketAccount) string {
	return firstNonEmpty(account.AccountID, account.UUID)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
