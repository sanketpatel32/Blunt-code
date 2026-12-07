package prscan

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"bluntcode/internal/auth"
	"bluntcode/internal/build"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/diffclassify"
	"bluntcode/internal/forge"
)

var (
	ErrNotPRScan                   = errors.New("scan is not a pull request scan with pinned PR metadata")
	ErrScanNotComplete             = errors.New("the scan has not completed")
	ErrCommentHashRequired         = errors.New("body_sha256 from a preview is required to post")
	ErrCommentBodyChanged          = errors.New("the comment body changed since the preview; preview again")
	ErrScanStale                   = errors.New("the pull request changed since this scan; rescan before posting")
	ErrCredentialRequired          = errors.New("posting needs a saved credential; anonymous access cannot comment")
	ErrCommentForbidden            = errors.New("the credential cannot comment on this pull request")
	ErrCommentConfirmationRequired = errors.New("couldn't confirm the earlier post; check the pull request, then post anyway to create a new comment")
	ErrCommentOutcomeUnknown       = errors.New("the host did not confirm the comment; retry to check whether it landed")
)

// CommentRequest is the whole client-controlled input of a post: no body,
// repository, PR number or comment ID. The body is always re-rendered here.
type CommentRequest struct {
	DryRun     bool
	BodySHA256 string
	ConfirmNew bool
}

type CommentResult struct {
	Body       string `json:"body"`
	BodySHA256 string `json:"body_sha256"`
	Posted     bool   `json:"posted"`
	Action     string `json:"action,omitempty"` // "created" or "updated"
	CommentID  string `json:"comment_id,omitempty"`
	PRURL      string `json:"pr_url,omitempty"`
}

// SetCommentDB enables summary comments. Without it Comment fails.
func (s *Service) SetCommentDB(db *database.DB) { s.db = db }

// Comment previews or posts the summary comment of one completed PR scan.
// The target PR comes only from the scan's pinned metadata and must still be
// the workspace's origin repository. A post requires the preview hash, a
// non-anonymous credential and a fresh head and base tip.
func (s *Service) Comment(ctx context.Context, scanID string, req CommentRequest) (CommentResult, error) {
	if s.db == nil {
		return CommentResult{}, fmt.Errorf("PR comments are not configured")
	}
	scan, err := s.db.Scan(ctx, scanID)
	if errors.Is(err, sql.ErrNoRows) {
		return CommentResult{}, ErrNotPRScan
	}
	if err != nil {
		return CommentResult{}, err
	}
	repo, number, err := commentTarget(scan)
	if err != nil {
		return CommentResult{}, err
	}
	if scan.State != "completed" && scan.State != "completed_with_warnings" {
		return CommentResult{}, ErrScanNotComplete
	}
	body, err := s.renderScanComment(ctx, scan, repo)
	if err != nil {
		return CommentResult{}, err
	}
	sum := sha256.Sum256([]byte(body))
	result := CommentResult{Body: body, BodySHA256: hex.EncodeToString(sum[:]), PRURL: canonicalPRURL(repo, number)}
	if req.DryRun {
		return result, nil
	}
	if req.BodySHA256 == "" {
		return CommentResult{}, ErrCommentHashRequired
	}
	if s.offline != nil && s.offline(ctx) {
		return CommentResult{}, ErrOffline
	}
	if !strings.EqualFold(req.BodySHA256, result.BodySHA256) {
		return CommentResult{}, ErrCommentBodyChanged
	}
	work, err := s.db.Workspace(ctx, scan.WorkspaceID)
	if err != nil {
		return CommentResult{}, err
	}
	workspaceRepo, err := s.workspaceRepo(ctx, work)
	if err != nil {
		return CommentResult{}, err
	}
	if !sameRepo(workspaceRepo, repo) {
		return CommentResult{}, ErrMismatchedRepo
	}
	resolution, err := s.resolver.ResolveForRepository(ctx, repo.Host, repo)
	if err != nil {
		return CommentResult{}, err
	}
	credential := resolution.Credential
	if credential.Kind == auth.KindAnonymous {
		return CommentResult{}, ErrCredentialRequired
	}
	client, err := s.newForge(credential)
	if err != nil {
		return CommentResult{}, forgeError(err, credential)
	}
	writer, ok := client.(forge.CommentWriter)
	if !ok {
		return CommentResult{}, fmt.Errorf("forge client cannot write comments")
	}
	key := ScanKey(repo, number)
	unlock := s.lockComment(key)
	defer unlock()
	if err := checkFresh(ctx, client, repo, number, scan.PRMeta); err != nil {
		return CommentResult{}, commentError(err, credential)
	}
	installID, err := s.db.InstallID(ctx)
	if err != nil {
		return CommentResult{}, err
	}
	action, commentID, err := s.upsert(ctx, client, writer, repo, number, key, scanID, body, CommentMarker(installID), req.ConfirmNew)
	if err != nil {
		return CommentResult{}, commentError(err, credential)
	}
	result.Posted, result.Action, result.CommentID = true, action, commentID
	return result, nil
}

// commentTarget derives the only PR a scan may comment on and checks that its
// pinned metadata is complete and agrees with the scan's diff key.
func commentTarget(scan core.Scan) (forge.RepoRef, int, error) {
	meta := scan.PRMeta
	if scan.Kind != core.ScanKindDiff || scan.DiffSource != "pr" || meta == nil || meta.Number <= 0 {
		return forge.RepoRef{}, 0, ErrNotPRScan
	}
	if _, err := validPinnedSHA(meta.HeadSHA); err != nil {
		return forge.RepoRef{}, 0, ErrNotPRScan
	}
	if _, err := validPinnedSHA(meta.BaseTipSHA); err != nil {
		return forge.RepoRef{}, 0, ErrNotPRScan
	}
	if meta.Host != string(forge.HostGitHub) && meta.Host != string(forge.HostBitbucket) {
		return forge.RepoRef{}, 0, ErrNotPRScan
	}
	repo, err := forge.ParseRemote("https://" + meta.Host + "/" + meta.Repo)
	if err != nil || ScanKey(repo, meta.Number) != scan.DiffKey {
		return forge.RepoRef{}, 0, ErrNotPRScan
	}
	return repo, meta.Number, nil
}

func (s *Service) renderScanComment(ctx context.Context, scan core.Scan, repo forge.RepoRef) (string, error) {
	var summary struct {
		Counts diffclassify.DiffCounts `json:"counts"`
	}
	if err := json.Unmarshal([]byte(scan.DiffSummaryJSON), &summary); err != nil {
		return "", fmt.Errorf("read diff summary: %w", err)
	}
	rows, err := s.db.PRCommentFindings(ctx, scan.ID, maxCommentRows)
	if err != nil {
		return "", err
	}
	installID, err := s.db.InstallID(ctx)
	if err != nil {
		return "", err
	}
	return renderComment(commentInput{
		Repo: repo, HeadSHA: scan.PRMeta.HeadSHA, BaseTipSHA: scan.PRMeta.BaseTipSHA,
		Verdict: scan.DiffVerdict, Counts: summary.Counts, Rows: rows,
		Version: build.Version, InstallID: installID,
	}, maxCommentChars), nil
}

// checkFresh refuses a post when the PR head or its base branch tip moved
// since the scan pinned them.
func checkFresh(ctx context.Context, client forge.Forge, repo forge.RepoRef, number int, meta *core.PRScanMeta) error {
	pr, err := client.GetPR(ctx, repo, number)
	if err != nil {
		return err
	}
	if !forge.SHAMatches(meta.HeadSHA, pr.HeadSHA) {
		return fmt.Errorf("%w (head moved)", ErrScanStale)
	}
	tip, err := client.BranchTip(ctx, repo, pr.BaseBranch)
	if err != nil {
		return err
	}
	if !strings.EqualFold(tip, meta.BaseTipSHA) {
		return fmt.Errorf("%w (base branch moved)", ErrScanStale)
	}
	return nil
}

func (s *Service) lockComment(key string) func() {
	value, _ := s.commentLocks.LoadOrStore(key, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// upsert edits this installation's comment when it owns one, and otherwise
// creates it behind a pending row so a lost reply can be reconciled.
func (s *Service) upsert(ctx context.Context, client forge.Forge, writer forge.CommentWriter, repo forge.RepoRef, number int, key, scanID, body, marker string, confirmNew bool) (string, string, error) {
	row, err := s.db.PRComment(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		row = database.PRComment{Key: key}
	} else if err != nil {
		return "", "", err
	}
	if row.State == "posted" && row.CommentID != "" {
		comment, err := writer.UpdatePRComment(ctx, repo, number, row.CommentID, body)
		if err == nil {
			return "updated", comment.ID, s.db.SavePRComment(ctx, database.PRComment{Key: key, State: "posted", CommentID: comment.ID, ScanID: scanID})
		}
		if !errors.Is(err, forge.ErrNotFound) {
			return "", "", err
		}
		// Our comment was deleted on the host: there is nothing left to
		// edit, so a new one is created below.
		row.State = ""
	}
	if row.State == "pending" && !confirmNew {
		adopted, err := s.reconcile(ctx, client, writer, repo, number, marker)
		if err != nil {
			return "", "", err
		}
		if adopted != "" {
			comment, err := writer.UpdatePRComment(ctx, repo, number, adopted, body)
			if err != nil {
				return "", "", err
			}
			return "updated", comment.ID, s.db.SavePRComment(ctx, database.PRComment{Key: key, State: "posted", CommentID: comment.ID, ScanID: scanID})
		}
	}
	if err := s.db.SavePRComment(ctx, database.PRComment{Key: key, State: "pending", ScanID: scanID}); err != nil {
		return "", "", err
	}
	comment, err := writer.CreatePRComment(ctx, repo, number, body)
	if err != nil {
		if forge.WriteOutcomeUnknown(err) {
			return "", "", fmt.Errorf("%w: %w", ErrCommentOutcomeUnknown, err)
		}
		_ = s.db.DeletePRComment(ctx, key)
		return "", "", err
	}
	return "created", comment.ID, s.db.SavePRComment(ctx, database.PRComment{Key: key, State: "posted", CommentID: comment.ID, ScanID: scanID})
}

// reconcile looks for the comment an earlier, unconfirmed POST may have
// created. It returns "" when none landed, the ID when exactly one marked
// comment is authored by this credential's identity, and
// ErrCommentConfirmationRequired otherwise: anyone can copy the marker, so an
// unverified match is never edited.
func (s *Service) reconcile(ctx context.Context, client forge.Forge, writer forge.CommentWriter, repo forge.RepoRef, number int, marker string) (string, error) {
	comments, err := writer.ListPRComments(ctx, repo, number)
	if err != nil {
		return "", err
	}
	var matches []forge.Comment
	for _, comment := range comments {
		if strings.Contains(comment.Body, marker) {
			matches = append(matches, comment)
		}
	}
	if len(matches) == 0 {
		return "", nil
	}
	if len(matches) > 1 {
		return "", ErrCommentConfirmationRequired
	}
	identity, err := client.Identity(ctx)
	if errors.Is(err, forge.ErrNoIdentity) {
		return "", ErrCommentConfirmationRequired
	}
	if err != nil {
		return "", err
	}
	if identity.ID == "" || identity.ID != matches[0].AuthorID {
		return "", ErrCommentConfirmationRequired
	}
	return matches[0].ID, nil
}

// commentError keeps the comment sentinels, maps a forge 403 to
// ErrCommentForbidden, and scrubs credential material from everything else.
func commentError(err error, credential auth.Credential) error {
	for _, sentinel := range []error{ErrScanStale, ErrCommentConfirmationRequired} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	var forgeErr *forge.Error
	if errors.As(err, &forgeErr) && forgeErr.StatusCode == 403 {
		return &sentinelError{message: scrubCredentialError(err, credential).Error(), sentinel: ErrCommentForbidden}
	}
	if errors.Is(err, ErrCommentOutcomeUnknown) {
		return &sentinelError{message: scrubCredentialError(err, credential).Error(), sentinel: ErrCommentOutcomeUnknown}
	}
	return forgeError(err, credential)
}
