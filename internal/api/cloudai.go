package api

import (
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/analyzers/secrets"
	"bluntcode/internal/cloudai"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/redact"
	"bluntcode/internal/secret"
)

// cloudAICredentialVault is the G3 vault seam. Tests substitute an in-memory
// implementation; production stores one DPAPI-encrypted file per provider.
type cloudAICredentialVault interface {
	Load(provider string) ([]byte, error)
	Save(provider string, key []byte) error
	Delete(provider string) error
}

type fileCloudAIVault struct{ dir string }

func cloudAICredentialFilename(provider string) (string, bool) {
	switch provider {
	case cloudai.ProviderOpenAICompatible:
		return "openai-compatible.key", true
	case cloudai.ProviderAnthropic:
		return "anthropic.key", true
	default:
		return "", false
	}
}

func (v fileCloudAIVault) store(provider string) (secret.Store, bool) {
	name, ok := cloudAICredentialFilename(provider)
	if !ok {
		return secret.Store{}, false
	}
	return secret.Store{Path: filepath.Join(v.dir, name)}, true
}

func (v fileCloudAIVault) Load(provider string) ([]byte, error) {
	store, ok := v.store(provider)
	if !ok {
		return nil, errors.New("unknown cloud AI provider")
	}
	return store.Load()
}
func (v fileCloudAIVault) Save(provider string, key []byte) error {
	store, ok := v.store(provider)
	if !ok {
		return errors.New("unknown cloud AI provider")
	}
	return store.Save(key)
}
func (v fileCloudAIVault) Delete(provider string) error {
	store, ok := v.store(provider)
	if !ok {
		return errors.New("unknown cloud AI provider")
	}
	return store.Delete()
}

type appSettingsResponse struct {
	database.AppSettings
	CloudAIKeyConfigured  bool `json:"cloud_ai_key_configured"`
	CloudAIVaultAvailable bool `json:"cloud_ai_vault_available"`
}

func cloudAIConfig(settings database.AppSettings) cloudai.Config {
	return cloudai.Config{Enabled: settings.CloudAIEnabled, Provider: strings.TrimSpace(settings.CloudAIProvider), Endpoint: strings.TrimSpace(settings.CloudAIEndpoint), Model: strings.TrimSpace(settings.CloudAIModel)}
}

func (s *Server) cloudAIKey(provider string) ([]byte, bool, error) {
	if !cloudai.ValidProvider(provider) || s.cloudAIVault == nil {
		return nil, false, nil
	}
	key, err := s.cloudAIVault.Load(provider)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := cloudai.ValidateCredential(key); err != nil {
		return nil, false, err
	}
	return key, true, nil
}

func (s *Server) settingsPayload(value database.AppSettings) appSettingsResponse {
	_, configured, err := s.cloudAIKey(strings.TrimSpace(value.CloudAIProvider))
	return appSettingsResponse{AppSettings: value, CloudAIKeyConfigured: err == nil && configured, CloudAIVaultAvailable: s.cloudAIVaultEnabled}
}

func validCloudAIProviderPath(r *http.Request) string {
	provider := strings.TrimSpace(r.PathValue("provider"))
	if !cloudai.ValidProvider(provider) {
		return ""
	}
	return provider
}

func (s *Server) cloudVaultReady(w http.ResponseWriter) bool {
	if !s.cloudAIVaultEnabled {
		fail(w, 400, "UNSUPPORTED_PLATFORM", "Encrypted cloud AI credential storage is only available on Windows.")
		return false
	}
	return true
}

func (s *Server) putCloudAICredential(w http.ResponseWriter, r *http.Request) {
	provider := validCloudAIProviderPath(r)
	if provider == "" {
		fail(w, 404, "CLOUD_AI_PROVIDER_NOT_FOUND", "Cloud AI provider was not found.")
		return
	}
	if !s.cloudVaultReady(w) {
		return
	}
	var input struct {
		Key string `json:"key"`
	}
	if err := decode(r, &input); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			fail(w, 400, "INVALID_JSON", invalidJSONMessage)
			return
		}
		fail(w, 400, "INVALID_CLOUD_AI_CREDENTIAL", "Provide only the cloud AI key field.")
		return
	}
	key := []byte(input.Key)
	if err := cloudai.ValidateCredential(key); err != nil {
		fail(w, 422, "INVALID_CLOUD_AI_CREDENTIAL", "The cloud AI key is empty or not a printable single-line value.")
		return
	}
	if err := s.cloudAIVault.Save(provider, key); err != nil {
		status := 500
		code := "CLOUD_AI_VAULT_ERROR"
		if errors.Is(err, secret.ErrUnsupported) {
			status, code = 400, "UNSUPPORTED_PLATFORM"
		}
		fail(w, status, code, "Could not save the cloud AI key in encrypted storage.")
		return
	}
	writeJSON(w, 200, map[string]any{"configured": true})
}

func (s *Server) deleteCloudAICredential(w http.ResponseWriter, r *http.Request) {
	provider := validCloudAIProviderPath(r)
	if provider == "" {
		fail(w, 404, "CLOUD_AI_PROVIDER_NOT_FOUND", "Cloud AI provider was not found.")
		return
	}
	if !s.cloudVaultReady(w) {
		return
	}
	if err := s.cloudAIVault.Delete(provider); err != nil {
		status := 500
		code := "CLOUD_AI_VAULT_ERROR"
		if errors.Is(err, secret.ErrUnsupported) {
			status, code = 400, "UNSUPPORTED_PLATFORM"
		}
		fail(w, status, code, "Could not remove the cloud AI key from encrypted storage.")
		return
	}
	w.WriteHeader(204)
}

type preparedCloudAI struct {
	scan               core.Scan
	finding            analyzers.Finding
	prepared           cloudai.Prepared
	payloadSHA256      string
	confirmationSHA256 string
}

// buildCloudAIRequest reconstructs the complete payload on the server from the
// stored finding, current settings, and pinned D4/G2 source. It accepts no
// caller prompt, source, model, endpoint, or provider override.
func (s *Server) buildCloudAIRequest(w http.ResponseWriter, r *http.Request) (preparedCloudAI, bool) {
	scanID, findingID := pathID(r), strings.ToLower(r.PathValue("findingID"))
	if !validID(scanID) || !validID(findingID) {
		fail(w, 404, "FINDING_NOT_FOUND", "Finding was not found.")
		return preparedCloudAI{}, false
	}
	scan, err := s.db.Scan(r.Context(), scanID)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "SCAN_NOT_FOUND", "Scan was not found.")
		return preparedCloudAI{}, false
	}
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not load scan.")
		return preparedCloudAI{}, false
	}
	finding, err := s.db.Finding(r.Context(), scanID, findingID)
	baseRow := false
	if errors.Is(err, sql.ErrNoRows) && scan.Kind == core.ScanKindDiff && scan.BaseScanID != "" {
		finding, err = s.db.Finding(r.Context(), scan.BaseScanID, findingID)
		baseRow = err == nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "FINDING_NOT_FOUND", "Finding was not found.")
		return preparedCloudAI{}, false
	}
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not load finding.")
		return preparedCloudAI{}, false
	}
	if analyzers.IsSecretFinding(finding) {
		fail(w, 422, "CLOUD_AI_SECRET_FINDING", "Secret findings are never sent to a cloud AI provider.")
		return preparedCloudAI{}, false
	}
	settings, err := s.db.AppSettings(r.Context())
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not load application settings.")
		return preparedCloudAI{}, false
	}
	if settings.Offline {
		fail(w, 409, "CLOUD_AI_OFFLINE", "Offline mode is enabled; cloud AI requests are never sent.")
		return preparedCloudAI{}, false
	}
	cfg := cloudAIConfig(settings)
	if !cfg.Enabled {
		fail(w, 422, "CLOUD_AI_DISABLED", "Cloud AI is off. Configure a provider, endpoint, model, and vault key before requesting remediation.")
		return preparedCloudAI{}, false
	}
	if err := cloudai.ValidateConfig(cfg); err != nil {
		fail(w, 422, "INVALID_CLOUD_AI_CONFIG", err.Error())
		return preparedCloudAI{}, false
	}
	if !s.cloudVaultReady(w) {
		return preparedCloudAI{}, false
	}
	_, configured, err := s.cloudAIKey(cfg.Provider)
	if err != nil {
		fail(w, 500, "CLOUD_AI_VAULT_ERROR", "Could not read the encrypted cloud AI key.")
		return preparedCloudAI{}, false
	}
	if !configured {
		fail(w, 422, "CLOUD_AI_KEY_REQUIRED", "Save the provider's cloud AI key in encrypted storage before requesting remediation.")
		return preparedCloudAI{}, false
	}
	work, err := s.db.Workspace(r.Context(), scan.WorkspaceID)
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not load workspace.")
		return preparedCloudAI{}, false
	}
	contents, loadErr := s.loadLocalAISource(r.Context(), scan, finding, baseRow, work)
	if failLocalAISourceError(w, loadErr) {
		return preparedCloudAI{}, false
	}
	// Masking must happen on the full contents, before the window is cut:
	// an excerpt can start inside a private key body where no BEGIN marker
	// remains visible, and only full-text line-span redaction covers that.
	masked := secrets.Mask(string(contents))
	excerpt, err := scopedLocalAIExcerpt([]byte(masked), finding.StartLine, finding.EndLine)
	if err != nil {
		fail(w, 422, "SOURCE_UNAVAILABLE", "This finding has no usable source location for cloud AI remediation.")
		return preparedCloudAI{}, false
	}
	scrub := func(value string) string { return redact.Credentials(secrets.Mask(value)) }
	prepared, err := cloudai.Prepare(cfg, cloudai.Input{RuleID: scrub(finding.RuleID), Title: scrub(finding.Title), Excerpt: scrub(excerpt)})
	if err != nil {
		fail(w, 422, "INVALID_CLOUD_AI_CONFIG", redact.Credentials(secrets.Mask(err.Error())))
		return preparedCloudAI{}, false
	}
	return preparedCloudAI{
		scan:               scan,
		finding:            finding,
		prepared:           prepared,
		payloadSHA256:      cloudai.PayloadSHA256(prepared.Body),
		confirmationSHA256: cloudai.ConfirmationSHA256(scan.ID, findingID, scan.Profile, prepared),
	}, true
}

func (s *Server) cloudAIPreview(w http.ResponseWriter, r *http.Request) {
	if hasBody(r) {
		fail(w, 400, "INVALID_CLOUD_AI_REQUEST", "Cloud AI preview requests do not accept a body.")
		return
	}
	built, ok := s.buildCloudAIRequest(w, r)
	if !ok {
		return
	}
	writeJSON(w, 200, map[string]any{
		"provider":            built.prepared.Provider,
		"endpoint":            built.prepared.Endpoint,
		"model":               built.prepared.Model,
		"scan_profile":        built.scan.Profile,
		"payload":             string(built.prepared.Body),
		"payload_sha256":      built.payloadSHA256,
		"confirmation_sha256": built.confirmationSHA256,
		"inert":               true,
	})
}

func (s *Server) cloudAISend(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PayloadSHA256      string `json:"payload_sha256"`
		ConfirmationSHA256 string `json:"confirmation_sha256"`
	}
	if err := decode(r, &input); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			fail(w, 400, "INVALID_JSON", invalidJSONMessage)
			return
		}
		fail(w, 400, "INVALID_CLOUD_AI_REQUEST", "Provide only the preview payload_sha256 and confirmation_sha256.")
		return
	}
	input.PayloadSHA256 = strings.TrimSpace(input.PayloadSHA256)
	input.ConfirmationSHA256 = strings.TrimSpace(input.ConfirmationSHA256)
	if len(input.PayloadSHA256) != 64 || len(input.ConfirmationSHA256) != 64 {
		fail(w, 422, "INVALID_CLOUD_AI_CONFIRMATION", "The payload or confirmation SHA256 is missing or invalid.")
		return
	}
	if _, err := hex.DecodeString(input.PayloadSHA256); err != nil {
		fail(w, 422, "INVALID_CLOUD_AI_CONFIRMATION", "The payload or confirmation SHA256 is missing or invalid.")
		return
	}
	if _, err := hex.DecodeString(input.ConfirmationSHA256); err != nil {
		fail(w, 422, "INVALID_CLOUD_AI_CONFIRMATION", "The payload or confirmation SHA256 is missing or invalid.")
		return
	}
	built, ok := s.buildCloudAIRequest(w, r)
	if !ok {
		return
	}
	if subtle.ConstantTimeCompare([]byte(input.PayloadSHA256), []byte(built.payloadSHA256)) != 1 || subtle.ConstantTimeCompare([]byte(input.ConfirmationSHA256), []byte(built.confirmationSHA256)) != 1 {
		fail(w, 409, "CLOUD_AI_CONFIRMATION_STALE", "The cloud AI request changed after preview. Preview it again before sending.")
		return
	}
	key, configured, err := s.cloudAIKey(built.prepared.Provider)
	if err != nil {
		fail(w, 500, "CLOUD_AI_VAULT_ERROR", "Could not read the encrypted cloud AI key.")
		return
	}
	if !configured {
		fail(w, 422, "CLOUD_AI_KEY_REQUIRED", "Save the provider's cloud AI key in encrypted storage before requesting remediation.")
		return
	}
	output, err := s.cloudAI.Send(r.Context(), built.prepared, key)
	if err != nil {
		message := redact.Credentials(secrets.Mask(err.Error()), string(key))
		switch {
		case errors.Is(err, cloudai.ErrRedirectRefused):
			fail(w, 502, "CLOUD_AI_REDIRECT_REFUSED", "The cloud AI endpoint attempted a redirect; redirects are never followed.")
		case errors.Is(err, cloudai.ErrEndpointNotPublic):
			fail(w, 422, "CLOUD_AI_ENDPOINT_BLOCKED", message)
		default:
			fail(w, 502, "CLOUD_AI_REQUEST_FAILED", message)
		}
		return
	}
	writeJSON(w, 200, map[string]any{"text": output.Text, "model": output.Model, "provider": output.Provider, "inert": true})
}
