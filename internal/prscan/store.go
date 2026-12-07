// Package prscan owns pull-request git storage and scan preparation. PR bytes
// live only in canonical app-owned bare repositories, never in the user's
// workspace clone.
package prscan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"bluntcode/internal/auth"
	"bluntcode/internal/core"
	"bluntcode/internal/forge"
	"bluntcode/internal/gitx"
	"bluntcode/internal/redact"
)

type bareRunner func(ctx context.Context, gitDir string, outputLimit int, extraEnv []string, args ...string) ([]byte, error)

// Store is the canonical app-owned bare-repository store. All mutations of
// one repository are serialized, and callers cannot choose its location.
type Store struct {
	root  string
	locks sync.Map
	// These are package-local test seams only. Production uses real git and
	// the canonical HTTPS URL; no shipped config, input, or environment can
	// replace either one.
	runBare   bareRunner
	remoteURL func(forge.RepoRef) string
}

func NewStore(dataDir string) *Store {
	return &Store{root: filepath.Join(dataDir, "git"), runBare: gitx.RunBareChecked}
}

func CanonicalGitURL(repo forge.RepoRef) string {
	return "https://" + string(repo.Host) + "/" + repo.Owner + "/" + repo.Repo + ".git"
}

func (s *Store) url(repo forge.RepoRef) string {
	if s.remoteURL != nil {
		return s.remoteURL(repo)
	}
	return CanonicalGitURL(repo)
}

func validateStoreRepo(repo forge.RepoRef) error {
	if repo.Host != forge.HostGitHub && repo.Host != forge.HostBitbucket {
		return fmt.Errorf("unsupported PR store host %q", repo.Host)
	}
	if err := validateStoreSegment("owner", repo.Owner); err != nil {
		return err
	}
	return validateStoreSegment("repository", repo.Repo)
}

func validateStoreSegment(kind, value string) error {
	if value == "" || value == "." || value == ".." {
		return fmt.Errorf("PR store %s is invalid", kind)
	}
	if strings.HasSuffix(value, ".") || strings.HasSuffix(value, " ") {
		return fmt.Errorf("PR store %s has an unsafe Windows trailing character", kind)
	}
	base := strings.TrimSuffix(strings.ToUpper(value), ".GIT")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return fmt.Errorf("PR store %s uses a Windows device alias", kind)
	}
	for _, r := range value {
		if r < 32 || r == 127 || strings.ContainsRune(`/\\?%*:|"<>`, r) {
			return fmt.Errorf("PR store %s contains an unsafe path character", kind)
		}
	}
	return nil
}

func storeKey(repo forge.RepoRef) string {
	return strings.ToLower(string(repo.Host) + "/" + repo.Owner + "/" + repo.Repo)
}

// Path returns the canonical path for repo after validating every segment.
func (s *Store) Path(repo forge.RepoRef) (string, error) {
	if err := validateStoreRepo(repo); err != nil {
		return "", err
	}
	return filepath.Join(s.root, string(repo.Host), strings.ToLower(repo.Owner), strings.ToLower(repo.Repo)+".git"), nil
}

func (s *Store) lock(repo forge.RepoRef) func() {
	lock, _ := s.locks.LoadOrStore(storeKey(repo), &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func credentialEnv(credential auth.Credential) []string {
	header := credential.GitAuthHeader()
	if header == "" {
		return nil
	}
	return []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.https://" + string(credential.Host) + "/.extraheader",
		"GIT_CONFIG_VALUE_0=" + header,
	}
}

func scrubCredentialError(err error, credentials ...auth.Credential) error {
	if err == nil {
		return nil
	}
	var known []string
	for _, credential := range credentials {
		known = append(known, credential.RedactionValues()...)
	}
	return errors.New(redact.Credentials(err.Error(), known...))
}

func validScanID(scanID string) bool {
	if scanID == "" || len(scanID) > 80 {
		return false
	}
	for _, r := range scanID {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func scanRef(scanID, side string) (string, error) {
	if !validScanID(scanID) {
		return "", fmt.Errorf("scan id is unsafe for a PR ref")
	}
	if side != "head" && side != "base" {
		return "", fmt.Errorf("scan ref side is invalid")
	}
	return "refs/bluntcode/scans/" + scanID + "/" + side, nil
}

// EnsureClone creates the canonical bare clone once. A partial clone is
// removed only inside the canonical app-owned path; a non-bare directory is
// never overwritten.
func (s *Store) EnsureClone(ctx context.Context, repo forge.RepoRef, credential auth.Credential) (string, error) {
	path, err := s.Path(repo)
	if err != nil {
		return "", err
	}
	unlock := s.lock(repo)
	defer unlock()
	if isBareStore(path) {
		return path, nil
	}
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("canonical PR store path is occupied by a non-bare repository")
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	_, err = s.runBare(ctx, path, 1<<20, credentialEnv(credential), "clone", "--bare", "--no-tags", "--no-recurse-submodules", "--", s.url(repo), path)
	if err != nil {
		_ = os.RemoveAll(path)
		return "", scrubCredentialError(fmt.Errorf("clone PR store: %w", err), credential)
	}
	if !isBareStore(path) {
		_ = os.RemoveAll(path)
		return "", fmt.Errorf("canonical PR store clone did not produce a bare repository")
	}
	return path, nil
}

func isBareStore(path string) bool {
	head, err := os.Stat(filepath.Join(path, "HEAD"))
	if err != nil || head.IsDir() {
		return false
	}
	objects, err := os.Stat(filepath.Join(path, "objects"))
	if err != nil || !objects.IsDir() {
		return false
	}
	refs, err := os.Stat(filepath.Join(path, "refs"))
	return err == nil && refs.IsDir()
}

// FetchPRRefs fetches the scan-scoped head and live base tip. Any failure or
// cancellation removes both scan refs before returning.
func (s *Store) FetchPRRefs(ctx context.Context, repo forge.RepoRef, pr forge.PR, scanID string, credential auth.Credential) (storePath, headRef, baseRef string, err error) {
	storePath, err = s.EnsureClone(ctx, repo, credential)
	if err != nil {
		return "", "", "", err
	}
	headRef, err = scanRef(scanID, "head")
	if err != nil {
		return "", "", "", err
	}
	baseRef, err = scanRef(scanID, "base")
	if err != nil {
		return "", "", "", err
	}
	unlock := s.lock(repo)
	defer unlock()
	// Return statements overwrite the named headRef/baseRef results before
	// defers run, so cleanup must close over independent copies.
	cleanupStorePath, cleanupHeadRef, cleanupBaseRef := storePath, headRef, baseRef
	success := false
	defer func() {
		if !success {
			if cleanupErr := gitx.DeleteRefs(context.Background(), cleanupStorePath, cleanupHeadRef, cleanupBaseRef); cleanupErr != nil && err != nil {
				err = errors.Join(err, fmt.Errorf("clean partial pull request refs: %w", cleanupErr))
			}
		}
	}()
	env := credentialEnv(credential)
	fetch := func(remote forge.RepoRef, refspec string) error {
		_, err := s.runBare(ctx, storePath, 1<<20, env, "fetch", "--no-tags", "--no-recurse-submodules", "--", s.url(remote), refspec)
		return err
	}
	if pr.HeadRepo.Host != repo.Host {
		return "", "", "", fmt.Errorf("pull request head repository is on a different host")
	}
	if repo.Host == forge.HostGitHub {
		if err = fetch(repo, "+refs/pull/"+fmt.Sprint(pr.Number)+"/head:"+headRef); err != nil {
			return "", "", "", scrubCredentialError(fmt.Errorf("fetch pull request head: %w", err), credential)
		}
	} else {
		if err = fetch(pr.HeadRepo, "+refs/heads/"+pr.HeadBranch+":"+headRef); err != nil {
			msg := "fetch pull request head"
			if pr.FromFork {
				msg += " (a destination-scoped Bitbucket access token may not be able to read a private fork)"
			}
			return "", "", "", scrubCredentialError(fmt.Errorf(msg+": %w", err), credential)
		}
	}
	if err = fetch(repo, "+refs/heads/"+pr.BaseBranch+":"+baseRef); err != nil {
		return "", "", "", scrubCredentialError(fmt.Errorf("fetch pull request base: %w", err), credential)
	}
	if ctx.Err() != nil {
		return "", "", "", ctx.Err()
	}
	success = true
	return storePath, headRef, baseRef, nil
}

// DeleteRefsForRepo removes both scan refs from one known store.
func (s *Store) DeleteRefsForRepo(ctx context.Context, repo forge.RepoRef, scanID string) error {
	path, err := s.Path(repo)
	if err != nil {
		return err
	}
	headRef, err := scanRef(scanID, "head")
	if err != nil {
		return err
	}
	baseRef, err := scanRef(scanID, "base")
	if err != nil {
		return err
	}
	unlock := s.lock(repo)
	defer unlock()
	return gitx.DeleteRefs(ctx, path, headRef, baseRef)
}

// DeleteScanRefs removes scan-scoped refs after scan rows are gone. The scan
// row's repository metadata is no longer available then, so the bounded
// app-owned hierarchy is walked; outside paths are never read.
// ponytail: walking the small v1 store fleet is simpler than another index;
// add that index if the number of stored repositories becomes large.
func (s *Store) DeleteScanRefs(ctx context.Context, scanID string) error {
	if !validScanID(scanID) {
		return nil
	}
	var errs []error
	_ = filepath.WalkDir(s.root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || !entry.IsDir() || !strings.HasSuffix(entry.Name(), ".git") || !isBareStore(path) {
			return nil
		}
		rel, err := filepath.Rel(s.root, path)
		if err != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 3 {
			return nil
		}
		repo := forge.RepoRef{Host: forge.Host(parts[0]), Owner: parts[1], Repo: strings.TrimSuffix(parts[2], ".git")}
		if validateStoreRepo(repo) != nil {
			return nil
		}
		if err := s.DeleteRefsForRepo(ctx, repo, scanID); err != nil {
			errs = append(errs, err)
		}
		return filepath.SkipDir
	})
	return errors.Join(errs...)
}

// DeleteScanRefsMany is the retention/delete entry point. Missing scan IDs
// and missing refs are not errors.
func (s *Store) DeleteScanRefsMany(ctx context.Context, scanIDs []string) error {
	var errs []error
	for _, scanID := range scanIDs {
		if err := s.DeleteScanRefs(ctx, scanID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// PreviewRepo resolves durable PR provenance to the canonical store. It never
// falls back to the workspace root. The path is returned even when the store
// or object is absent so the pinned cat-file read reports source_unavailable
// without probing the user's repository or network.
func (s *Store) PreviewRepo(scan core.Scan) (string, bool) {
	if scan.DiffSource != "pr" || scan.PRMeta == nil {
		return "", false
	}
	parts := strings.Split(scan.PRMeta.Repo, "/")
	if len(parts) != 2 {
		return "", false
	}
	repo := forge.RepoRef{Host: forge.Host(scan.PRMeta.Host), Owner: parts[0], Repo: parts[1]}
	path, err := s.Path(repo)
	if err != nil {
		return "", false
	}
	return path, true
}
