package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Comment is one top-level pull request comment. ID is the host's numeric
// comment ID as decimal text; AuthorID uses the same form as Identity.ID.
type Comment struct {
	ID       string
	Body     string
	AuthorID string
}

// CommentWriter is the only write surface of the forge clients: creating and
// editing one PR summary comment. Every path is built from a validated
// RepoRef, a positive PR number and a numeric comment ID, so a write can only
// address a comment on that PR's repository.
type CommentWriter interface {
	ListPRComments(ctx context.Context, repo RepoRef, number int) ([]Comment, error)
	CreatePRComment(ctx context.Context, repo RepoRef, number int, body string) (Comment, error)
	UpdatePRComment(ctx context.Context, repo RepoRef, number int, commentID, body string) (Comment, error)
}

// WriteOutcomeUnknown reports whether a failed write may still have been
// applied. Only a 4xx answer (other than 408) proves the host refused it;
// a transport error, timeout, 5xx or an unreadable success reply may hide a
// comment that landed.
func WriteOutcomeUnknown(err error) bool {
	var forgeErr *Error
	if errors.As(err, &forgeErr) && forgeErr.StatusCode >= 400 && forgeErr.StatusCode < 500 && forgeErr.StatusCode != http.StatusRequestTimeout {
		return false
	}
	return err != nil
}

// maxCommentPages bounds comment listing; a PR with more than this many pages
// of comments is refused rather than scanned without limit.
const maxCommentPages = 50

func validCommentID(id string) bool {
	if id == "" || len(id) > 20 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return id != "0"
}

func commentTarget(number int, commentID string) error {
	if number <= 0 {
		return fmt.Errorf("pull request number must be positive")
	}
	if commentID != "" && !validCommentID(commentID) {
		return fmt.Errorf("comment ID must be a positive decimal number")
	}
	return nil
}

type githubComment struct {
	ID   int64       `json:"id"`
	Body string      `json:"body"`
	User *githubUser `json:"user"`
}

func (c *githubClient) convertComment(op string, raw githubComment) (Comment, error) {
	if raw.ID <= 0 {
		return Comment{}, c.api.protocolError(op, "response comment has no ID")
	}
	comment := Comment{ID: strconv.FormatInt(raw.ID, 10), Body: raw.Body}
	if raw.User != nil {
		comment.AuthorID = raw.User.idString()
	}
	return comment, nil
}

func (c *githubClient) ListPRComments(ctx context.Context, repo RepoRef, number int) ([]Comment, error) {
	if err := commentTarget(number, ""); err != nil {
		return nil, err
	}
	path, err := c.repoPath(repo)
	if err != nil {
		return nil, err
	}
	nextURL := c.api.apiURL(path+"/issues/"+strconv.Itoa(number)+"/comments") + "?per_page=100"
	var out []Comment
	for page := 0; nextURL != ""; page++ {
		if page == maxCommentPages {
			return nil, c.api.protocolError("list comments", "pull request has too many comments to search")
		}
		var raw []githubComment
		header, err := c.api.getJSON(ctx, "list comments", nextURL, &raw)
		if err != nil {
			return nil, err
		}
		for _, item := range raw {
			comment, err := c.convertComment("list comments", item)
			if err != nil {
				return nil, err
			}
			out = append(out, comment)
		}
		if nextURL, err = parseGitHubNextLink(header.Get("Link")); err != nil {
			return nil, c.api.protocolError("list comments", err.Error())
		}
	}
	return out, nil
}

func (c *githubClient) CreatePRComment(ctx context.Context, repo RepoRef, number int, body string) (Comment, error) {
	if err := commentTarget(number, ""); err != nil {
		return Comment{}, err
	}
	path, err := c.repoPath(repo)
	if err != nil {
		return Comment{}, err
	}
	var raw githubComment
	if err := c.api.sendJSON(ctx, "create comment", http.MethodPost, c.api.apiURL(path+"/issues/"+strconv.Itoa(number)+"/comments"), map[string]string{"body": body}, &raw); err != nil {
		return Comment{}, err
	}
	return c.convertComment("create comment", raw)
}

// UpdatePRComment edits a comment by ID. GitHub's edit route is repo-scoped,
// not PR-scoped; callers pass only IDs they created or adopted on this PR.
func (c *githubClient) UpdatePRComment(ctx context.Context, repo RepoRef, number int, commentID, body string) (Comment, error) {
	if err := commentTarget(number, commentID); err != nil {
		return Comment{}, err
	}
	path, err := c.repoPath(repo)
	if err != nil {
		return Comment{}, err
	}
	var raw githubComment
	if err := c.api.sendJSON(ctx, "update comment", http.MethodPatch, c.api.apiURL(path+"/issues/comments/"+commentID), map[string]string{"body": body}, &raw); err != nil {
		return Comment{}, err
	}
	comment, err := c.convertComment("update comment", raw)
	if err == nil && comment.ID != commentID {
		return Comment{}, c.api.protocolError("update comment", "response comment ID does not match the request")
	}
	return comment, err
}

type bitbucketComment struct {
	ID      int64 `json:"id"`
	Deleted bool  `json:"deleted"`
	Content struct {
		Raw string `json:"raw"`
	} `json:"content"`
	User   *bitbucketAccount `json:"user"`
	Inline *struct{}         `json:"inline"`
	Parent *struct{}         `json:"parent"`
}

type bitbucketCommentBody struct {
	Content struct {
		Raw string `json:"raw"`
	} `json:"content"`
}

func newBitbucketCommentBody(body string) bitbucketCommentBody {
	var out bitbucketCommentBody
	out.Content.Raw = body
	return out
}

func (c *bitbucketClient) convertComment(op string, raw bitbucketComment) (Comment, error) {
	if raw.ID <= 0 {
		return Comment{}, c.api.protocolError(op, "response comment has no ID")
	}
	comment := Comment{ID: strconv.FormatInt(raw.ID, 10), Body: raw.Content.Raw}
	if raw.User != nil {
		comment.AuthorID = bitbucketAccountID(*raw.User)
	}
	return comment, nil
}

func (c *bitbucketClient) commentsPath(repo RepoRef, number int, commentID string) (string, error) {
	if err := commentTarget(number, commentID); err != nil {
		return "", err
	}
	path, err := c.repoPath(repo)
	if err != nil {
		return "", err
	}
	path += "/pullrequests/" + strconv.Itoa(number) + "/comments"
	if commentID != "" {
		path += "/" + commentID
	}
	return path, nil
}

// ListPRComments returns live top-level comments only: deleted, inline and
// reply comments can never be the summary comment.
func (c *bitbucketClient) ListPRComments(ctx context.Context, repo RepoRef, number int) ([]Comment, error) {
	path, err := c.commentsPath(repo, number, "")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("pagelen", "100")
	nextURL := c.api.apiURL(path) + "?" + query.Encode()
	var out []Comment
	for page := 0; nextURL != ""; page++ {
		if page == maxCommentPages {
			return nil, c.api.protocolError("list comments", "pull request has too many comments to search")
		}
		var raw struct {
			Values []bitbucketComment `json:"values"`
			Next   string             `json:"next"`
		}
		if _, err := c.api.getJSON(ctx, "list comments", nextURL, &raw); err != nil {
			return nil, err
		}
		for _, item := range raw.Values {
			if item.Deleted || item.Inline != nil || item.Parent != nil {
				continue
			}
			comment, err := c.convertComment("list comments", item)
			if err != nil {
				return nil, err
			}
			out = append(out, comment)
		}
		nextURL = raw.Next
	}
	return out, nil
}

func (c *bitbucketClient) CreatePRComment(ctx context.Context, repo RepoRef, number int, body string) (Comment, error) {
	path, err := c.commentsPath(repo, number, "")
	if err != nil {
		return Comment{}, err
	}
	var raw bitbucketComment
	if err := c.api.sendJSON(ctx, "create comment", http.MethodPost, c.api.apiURL(path), newBitbucketCommentBody(body), &raw); err != nil {
		return Comment{}, err
	}
	return c.convertComment("create comment", raw)
}

func (c *bitbucketClient) UpdatePRComment(ctx context.Context, repo RepoRef, number int, commentID, body string) (Comment, error) {
	path, err := c.commentsPath(repo, number, commentID)
	if err != nil {
		return Comment{}, err
	}
	var raw bitbucketComment
	if err := c.api.sendJSON(ctx, "update comment", http.MethodPut, c.api.apiURL(path), newBitbucketCommentBody(body), &raw); err != nil {
		return Comment{}, err
	}
	comment, err := c.convertComment("update comment", raw)
	if err == nil && comment.ID != commentID {
		return Comment{}, c.api.protocolError("update comment", "response comment ID does not match the request")
	}
	return comment, err
}
