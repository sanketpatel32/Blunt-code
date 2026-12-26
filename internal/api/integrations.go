package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"bluntcode/internal/auth"
	"bluntcode/internal/forge"
	"bluntcode/internal/process"
	"bluntcode/internal/redact"
)

const (
	integrationIdentityAvailable  = "available"
	integrationIdentityLess       = "identity_less"
	integrationIdentityUnverified = "unverified"
	integrationIdentityAnonymous  = "anonymous"
	integrationIdentityError      = "error"

	integrationRepoValidated  = "validated"
	integrationRepoUnverified = "unverified"
	integrationRepoAnonymous  = "anonymous"
	integrationRepoError      = "error"
)

var integrationHosts = []forge.Host{forge.HostGitHub, forge.HostBitbucket}

type integrationCredentialResolver interface {
	Resolve(ctx context.Context, host forge.Host) (auth.Resolution, error)
	ResolveForRepository(ctx context.Context, host forge.Host, repo forge.RepoRef) (auth.Resolution, error)
}

type integrationDeps struct {
	resolver           integrationCredentialResolver
	vault              auth.Vault
	validateRepository func(ctx context.Context, credential auth.Credential, repo forge.RepoRef) error
	lookupIdentity     func(ctx context.Context, credential auth.Credential) (forge.Identity, error)
	remoteURL          func(ctx context.Context, root string) (string, error)
}

func newIntegrationDeps(dataDir string) integrationDeps {
	vault := auth.NewFileVault(dataDir)
	validationHTTP := &http.Client{Timeout: 8 * time.Second}
	return integrationDeps{
		resolver: auth.NewChain(vault),
		vault:    vault,
		validateRepository: func(ctx context.Context, credential auth.Credential, repo forge.RepoRef) error {
			return auth.ValidateRepository(ctx, credential, repo, validationHTTP)
		},
		lookupIdentity: func(ctx context.Context, credential auth.Credential) (forge.Identity, error) {
			return auth.LookupIdentity(ctx, credential, validationHTTP)
		},
		remoteURL: resolveOriginRemote,
	}
}

type integrationView struct {
	Host           forge.Host      `json:"host"`
	Connected      bool            `json:"connected"`
	Source         auth.Source     `json:"source"`
	CredentialKind auth.Kind       `json:"credential_kind"`
	Identity       *forge.Identity `json:"identity,omitempty"`
	IdentityState  string          `json:"identity_state"`
	RepoAccess     string          `json:"repo_access"`
	Message        string          `json:"message,omitempty"`
	WorkspaceID    string          `json:"workspace_id,omitempty"`
	Repository     string          `json:"repository,omitempty"`
}

type integrationTokenRequest struct {
	Token       string `json:"token"`
	Email       string `json:"email,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	Intent      string `json:"intent,omitempty"`
}

type integrationScope struct {
	WorkspaceID string
	Repo        forge.RepoRef
}

type integrationRequestError struct {
	status  int
	code    string
	message string
	field   string
}

func (e *integrationRequestError) write(w http.ResponseWriter) {
	if e.field != "" {
		failField(w, e.status, e.code, e.message, e.field)
		return
	}
	fail(w, e.status, e.code, e.message)
}

func canonicalIntegrationHost(raw string) (forge.Host, bool) {
	for _, host := range integrationHosts {
		if strings.EqualFold(raw, string(host)) {
			return host, true
		}
	}
	return "", false
}

func (s *Server) listIntegrations(w http.ResponseWriter, r *http.Request) {
	scope, requestErr := s.integrationRequestScope(r.Context(), r.URL.Query().Get("workspace_id"))
	if requestErr != nil {
		requestErr.write(w)
		return
	}
	offline, err := s.integrationOffline(r.Context())
	if err != nil {
		fail(w, 500, "SETTINGS_READ_FAILED", "Integration settings could not be read.")
		return
	}
	items := make([]integrationView, 0, len(integrationHosts))
	for _, host := range integrationHosts {
		items = append(items, s.currentIntegrationView(r.Context(), host, scope, offline))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) putIntegrationToken(w http.ResponseWriter, r *http.Request) {
	host, ok := canonicalIntegrationHost(r.PathValue("host"))
	if !ok {
		fail(w, http.StatusBadRequest, "INTEGRATION_HOST_UNSUPPORTED", "Integration host must be github.com or bitbucket.org.")
		return
	}
	var input integrationTokenRequest
	if err := decode(r, &input); err != nil {
		fail(w, http.StatusBadRequest, "INVALID_JSON", invalidJSONMessage)
		return
	}
	intent := strings.TrimSpace(input.Intent)
	if intent == "" {
		intent = "store"
	}
	if intent != "store" && intent != "test" {
		failField(w, http.StatusBadRequest, "INVALID_INTENT", "Intent must be store or test.", "intent")
		return
	}

	scope, requestErr := s.integrationRequestScope(r.Context(), input.WorkspaceID)
	if requestErr != nil {
		requestErr.write(w)
		return
	}
	if scope != nil && scope.Repo.Host != host {
		failField(w, http.StatusUnprocessableEntity, "INTEGRATION_HOST_MISMATCH", "The selected workspace remote belongs to a different integration host.", "workspace_id")
		return
	}
	offline, err := s.integrationOffline(r.Context())
	if err != nil {
		fail(w, 500, "SETTINGS_READ_FAILED", "Integration settings could not be read.")
		return
	}

	var credential auth.Credential
	source := auth.SourceVault
	if input.Token != "" || intent == "store" {
		if input.Token == "" {
			failField(w, http.StatusBadRequest, "TOKEN_REQUIRED", "Token is required when storing an integration credential.", "token")
			return
		}
		credential, requestErr = integrationInputCredential(host, input)
		if requestErr != nil {
			requestErr.write(w)
			return
		}
	} else {
		resolution, err := s.resolveIntegrationCredential(r.Context(), host, scope, offline)
		if err != nil {
			fail(w, http.StatusInternalServerError, "CREDENTIAL_RESOLUTION_FAILED", "The integration credential could not be resolved.")
			return
		}
		credential = resolution.Credential
		source = resolution.Credential.Source
		if credential.Kind == auth.KindAnonymous {
			fail(w, http.StatusNotFound, "INTEGRATION_CREDENTIAL_MISSING", "No integration credential is available to test.")
			return
		}
	}

	view, validationErr := s.validateIntegrationCredential(r.Context(), credential, scope, offline)
	if validationErr != nil {
		validationErr.write(w)
		return
	}
	view.Source = source
	if intent == "store" {
		if s.integrations.vault == nil {
			fail(w, http.StatusInternalServerError, "CREDENTIAL_STORE_ERROR", "Credential storage is unavailable.")
			return
		}
		if err := s.integrations.vault.Save(host, credential); err != nil {
			fail(w, http.StatusInternalServerError, "CREDENTIAL_STORE_ERROR", "The credential passed validation but could not be stored.")
			return
		}
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) deleteIntegrationToken(w http.ResponseWriter, r *http.Request) {
	host, ok := canonicalIntegrationHost(r.PathValue("host"))
	if !ok {
		fail(w, http.StatusBadRequest, "INTEGRATION_HOST_UNSUPPORTED", "Integration host must be github.com or bitbucket.org.")
		return
	}
	if s.integrations.vault == nil {
		fail(w, http.StatusInternalServerError, "CREDENTIAL_STORE_ERROR", "Credential storage is unavailable.")
		return
	}
	if err := s.integrations.vault.Delete(host); err != nil {
		fail(w, http.StatusInternalServerError, "CREDENTIAL_STORE_ERROR", "The stored integration credential could not be removed.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func integrationInputCredential(host forge.Host, input integrationTokenRequest) (auth.Credential, *integrationRequestError) {
	credential := auth.Credential{Host: host, Token: input.Token, Email: strings.TrimSpace(input.Email)}
	switch host {
	case forge.HostGitHub:
		credential.Kind = auth.KindGitHubToken
		if input.Email != "" {
			return auth.Credential{}, &integrationRequestError{status: http.StatusBadRequest, code: "INVALID_CREDENTIAL", message: "GitHub tokens do not use an email address.", field: "email"}
		}
	case forge.HostBitbucket:
		if credential.Email == "" {
			credential.Kind = auth.KindBitbucketAccessToken
		} else {
			credential.Kind = auth.KindBitbucketUserToken
		}
	}
	if err := credential.Validate(); err != nil {
		field := "token"
		if strings.Contains(err.Error(), "email") {
			field = "email"
		}
		return auth.Credential{}, &integrationRequestError{status: http.StatusBadRequest, code: "INVALID_CREDENTIAL", message: "The credential is not in a valid form for this host.", field: field}
	}
	return credential, nil
}

func (s *Server) integrationRequestScope(ctx context.Context, workspaceID string) (*integrationScope, *integrationRequestError) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, nil
	}
	workspaceID = strings.ToLower(workspaceID)
	if !validID(workspaceID) {
		return nil, &integrationRequestError{status: http.StatusBadRequest, code: "INVALID_WORKSPACE_ID", message: "Workspace id is not a valid id.", field: "workspace_id"}
	}
	workspace, err := s.db.Workspace(ctx, workspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &integrationRequestError{status: http.StatusNotFound, code: "WORKSPACE_NOT_FOUND", message: "Workspace was not found."}
	}
	if err != nil {
		return nil, &integrationRequestError{status: http.StatusInternalServerError, code: "WORKSPACE_READ_FAILED", message: "Workspace could not be read."}
	}
	remote, err := s.integrations.remoteURL(ctx, workspace.RootPath)
	if err != nil || strings.TrimSpace(remote) == "" {
		return nil, &integrationRequestError{status: http.StatusUnprocessableEntity, code: "WORKSPACE_REMOTE_UNAVAILABLE", message: "The workspace does not have a readable origin remote.", field: "workspace_id"}
	}
	repo, err := forge.ParseRemote(remote)
	if err != nil {
		return nil, &integrationRequestError{status: http.StatusUnprocessableEntity, code: "WORKSPACE_REMOTE_UNSUPPORTED", message: "The workspace origin remote is not a supported GitHub or Bitbucket repository.", field: "workspace_id"}
	}
	return &integrationScope{WorkspaceID: workspaceID, Repo: repo}, nil
}

func (s *Server) integrationOffline(ctx context.Context) (bool, error) {
	settings, err := s.db.AppSettings(ctx)
	if err != nil {
		return false, err
	}
	return settings.Offline, nil
}

func (s *Server) resolveIntegrationCredential(ctx context.Context, host forge.Host, scope *integrationScope, offline bool) (auth.Resolution, error) {
	if scope != nil && scope.Repo.Host == host && !offline {
		return s.integrations.resolver.ResolveForRepository(ctx, host, scope.Repo)
	}
	return s.integrations.resolver.Resolve(ctx, host)
}

func (s *Server) currentIntegrationView(ctx context.Context, host forge.Host, scope *integrationScope, offline bool) integrationView {
	view := integrationView{
		Host:           host,
		Source:         auth.SourceAnonymous,
		CredentialKind: auth.KindAnonymous,
		IdentityState:  integrationIdentityUnverified,
		RepoAccess:     integrationRepoUnverified,
	}
	hostScope := scope
	if scope != nil && scope.Repo.Host != host {
		hostScope = nil
		view.Message = "The selected workspace remote belongs to a different host."
	}
	if hostScope != nil {
		view.WorkspaceID = hostScope.WorkspaceID
		view.Repository = hostScope.Repo.Owner + "/" + hostScope.Repo.Repo
	}
	resolution, err := s.resolveIntegrationCredential(ctx, host, hostScope, offline)
	if err != nil {
		view.IdentityState = integrationIdentityError
		view.RepoAccess = integrationRepoError
		view.Message = "Credential resolution failed."
		return view
	}
	credential := resolution.Credential
	view.Source = credential.Source
	view.CredentialKind = credential.Kind
	view.Connected = credential.Kind != auth.KindAnonymous
	if credential.Kind == auth.KindAnonymous {
		view.IdentityState = integrationIdentityAnonymous
		view.RepoAccess = integrationRepoAnonymous
		return view
	}
	if offline {
		if credential.Kind == auth.KindBitbucketAccessToken {
			view.IdentityState = integrationIdentityLess
		}
		view.Message = appendIntegrationMessage(view.Message, "Offline mode is on; validation is paused.")
		return view
	}

	identity, identityErr := s.integrations.lookupIdentity(ctx, credential)
	if identityErr == nil {
		copy := identity
		view.Identity = &copy
		view.IdentityState = integrationIdentityAvailable
	} else if errors.Is(identityErr, forge.ErrNoIdentity) {
		view.IdentityState = integrationIdentityLess
	} else {
		view.IdentityState = integrationIdentityError
		view.Message = appendIntegrationMessage(view.Message, "Identity check failed: "+safeIntegrationError(identityErr, credential))
	}
	if hostScope != nil {
		if err := s.integrations.validateRepository(ctx, credential, hostScope.Repo); err != nil {
			view.RepoAccess = integrationRepoError
			view.Message = appendIntegrationMessage(view.Message, "Repository access check failed: "+safeIntegrationError(err, credential))
		} else {
			view.RepoAccess = integrationRepoValidated
		}
	}
	return view
}

func (s *Server) validateIntegrationCredential(ctx context.Context, credential auth.Credential, scope *integrationScope, offline bool) (integrationView, *integrationRequestError) {
	view := integrationView{
		Host:           credential.Host,
		Connected:      credential.Kind != auth.KindAnonymous,
		Source:         credential.Source,
		CredentialKind: credential.Kind,
		IdentityState:  integrationIdentityUnverified,
		RepoAccess:     integrationRepoUnverified,
	}
	if scope != nil {
		view.WorkspaceID = scope.WorkspaceID
		view.Repository = scope.Repo.Owner + "/" + scope.Repo.Repo
	}
	requiresNetwork := scope != nil || credential.Kind == auth.KindGitHubToken || credential.Kind == auth.KindBitbucketUserToken
	if offline && requiresNetwork {
		return view, &integrationRequestError{status: http.StatusConflict, code: "OFFLINE", message: "Offline mode is on, so integration validation is unavailable."}
	}
	if scope != nil {
		if err := s.integrations.validateRepository(ctx, credential, scope.Repo); err != nil {
			return view, integrationValidationError(err)
		}
		view.RepoAccess = integrationRepoValidated
		s.fillIntegrationIdentity(ctx, &view, credential)
		return view, nil
	}

	switch credential.Kind {
	case auth.KindGitHubToken:
		identity, err := s.integrations.lookupIdentity(ctx, credential)
		if err != nil {
			return view, integrationValidationError(err)
		}
		copy := identity
		view.Identity = &copy
		view.IdentityState = integrationIdentityAvailable
	case auth.KindBitbucketUserToken:
		identity, err := s.integrations.lookupIdentity(ctx, credential)
		if err == nil {
			copy := identity
			view.Identity = &copy
			view.IdentityState = integrationIdentityAvailable
		} else if errors.Is(err, forge.ErrNoIdentity) {
			// Bitbucket answers 403 for a valid user API token without the
			// account scope. That proves authentication while deliberately
			// exposing no identity.
			view.IdentityState = integrationIdentityLess
		} else {
			return view, integrationValidationError(err)
		}
	case auth.KindBitbucketAccessToken:
		// Repository access tokens do not expose identity. Without repository
		// scope there is no safe validation call, so they remain unverified
		// until repository use.
		view.IdentityState = integrationIdentityLess
	}
	return view, nil
}

func (s *Server) fillIntegrationIdentity(ctx context.Context, view *integrationView, credential auth.Credential) {
	identity, err := s.integrations.lookupIdentity(ctx, credential)
	if err == nil {
		copy := identity
		view.Identity = &copy
		view.IdentityState = integrationIdentityAvailable
	} else if errors.Is(err, forge.ErrNoIdentity) {
		view.IdentityState = integrationIdentityLess
	} else {
		view.IdentityState = integrationIdentityError
		view.Message = appendIntegrationMessage(view.Message, "Identity check failed: "+safeIntegrationError(err, credential))
	}
}

func integrationValidationError(err error) *integrationRequestError {
	statusCode := 0
	var forgeErr *forge.Error
	if errors.As(err, &forgeErr) {
		statusCode = forgeErr.StatusCode
	}
	if errors.Is(err, forge.ErrNotFound) || statusCode == http.StatusNotFound || (statusCode == http.StatusForbidden && forgeErr != nil && forgeErr.Op == "validate repository") {
		return &integrationRequestError{status: http.StatusUnprocessableEntity, code: "INTEGRATION_REPOSITORY_INACCESSIBLE", message: "The repository was not found or this credential cannot read it."}
	}
	if errors.Is(err, forge.ErrAuth) || statusCode == http.StatusUnauthorized {
		return &integrationRequestError{status: http.StatusUnprocessableEntity, code: "INTEGRATION_CREDENTIAL_REJECTED", message: "The integration host rejected this credential."}
	}
	return &integrationRequestError{status: http.StatusBadGateway, code: "INTEGRATION_VALIDATION_FAILED", message: "The integration host could not validate this credential."}
}

func resolveOriginRemote(ctx context.Context, root string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := process.CommandContext(ctx, "git", "-C", root, "config", "--local", "--get", "remote.origin.url")
	cmd.Env = integrationGitConfigEnv()
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read origin remote: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func integrationGitConfigEnv() []string {
	filtered := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == "GIT_DIR" || key == "GIT_WORK_TREE" || key == "GIT_CONFIG" || key == "GIT_CONFIG_COUNT" || strings.HasPrefix(key, "GIT_CONFIG_KEY_") || strings.HasPrefix(key, "GIT_CONFIG_VALUE_") {
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
}

func safeIntegrationError(err error, credential auth.Credential) string {
	if err == nil {
		return ""
	}
	message := strings.Join(strings.Fields(err.Error()), " ")
	message = redact.Credentials(message, credential.RedactionValues()...)
	if len(message) > 240 {
		message = message[:240] + "…"
	}
	return message
}

func appendIntegrationMessage(existing, addition string) string {
	if existing == "" {
		return addition
	}
	return existing + " " + addition
}
