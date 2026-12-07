package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/cloudai"
	"bluntcode/internal/database"
)

const testCloudKey = "sk-test-cloud-0123456789"

type memoryCloudVault struct{ values map[string][]byte }

func newMemoryCloudVault() *memoryCloudVault { return &memoryCloudVault{values: map[string][]byte{}} }
func (v *memoryCloudVault) Load(provider string) ([]byte, error) {
	value, ok := v.values[provider]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), value...), nil
}
func (v *memoryCloudVault) Save(provider string, key []byte) error {
	v.values[provider] = append([]byte(nil), key...)
	return nil
}
func (v *memoryCloudVault) Delete(provider string) error {
	delete(v.values, provider)
	return nil
}

type cloudDoer struct {
	calls    int
	body     []byte
	request  *http.Request
	status   int
	response string
}

func (d *cloudDoer) Do(req *http.Request) (*http.Response, error) {
	d.calls++
	d.request = req.Clone(context.Background())
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	d.body = body
	status := d.status
	if status == 0 {
		status = 200
	}
	response := d.response
	if response == "" {
		response = `{"model":"cloud-fake","choices":[{"message":{"content":"cloud remediation"}}]}`
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response)), Request: req}, nil
}

func installCloudTestDeps(t *testing.T, s *Server) (*cloudDoer, *memoryCloudVault) {
	t.Helper()
	doer := &cloudDoer{}
	vault := newMemoryCloudVault()
	if err := vault.Save(cloudai.ProviderOpenAICompatible, []byte(testCloudKey)); err != nil {
		t.Fatal(err)
	}
	s.cloudAI = cloudai.NewClient(doer)
	s.cloudAIVault = vault
	s.cloudAIVaultEnabled = true
	return doer, vault
}

func saveCloudSettings(t *testing.T, s *Server, endpoint string) {
	t.Helper()
	if err := s.db.SaveAppSettings(context.Background(), database.AppSettings{CloudAIEnabled: true, CloudAIProvider: cloudai.ProviderOpenAICompatible, CloudAIEndpoint: endpoint, CloudAIModel: "cloud-fake"}); err != nil {
		t.Fatal(err)
	}
}

func seedCloudFinding(t *testing.T, s *Server) (string, string) {
	t.Helper()
	f := finding("test", "RULE", "main.py", "finding message must not be sent", analyzers.SeverityHigh, analyzers.CategorySecurity)
	f.Title, f.StartLine, f.EndLine = "Use parameterized queries", 1, 1
	scanID, findingID, _ := createPinnedDiffFinding(t, s, "password = \"test-secret-value\"\n", f)
	return scanID, findingID
}

func cloudURL(scanID, findingID, action string) string {
	return "/api/v1/scans/" + scanID + "/findings/" + findingID + "/cloud-ai/" + action
}

func cloudSendBody(payloadSHA256, confirmationSHA256 string) string {
	return `{"payload_sha256":"` + payloadSHA256 + `","confirmation_sha256":"` + confirmationSHA256 + `"}`
}

func TestCloudAISettingsAndCredentialVaultNeverExposeKey(t *testing.T) {
	s := testServer(t)
	_, vault := installCloudTestDeps(t, s)
	vault.Delete(cloudai.ProviderOpenAICompatible)

	response := send(t, s, http.MethodPut, "/api/v1/cloud-ai/credentials/openai-compatible", `{"key":"`+testCloudKey+`"}`)
	if response.Code != 200 {
		t.Fatalf("put credential = %d %s", response.Code, response.Body.String())
	}
	stored, err := vault.Load(cloudai.ProviderOpenAICompatible)
	if err != nil || string(stored) != testCloudKey {
		t.Fatalf("stored key mismatch err=%v", err)
	}
	body := `{"cloud_ai_provider":"openai-compatible","cloud_ai_endpoint":"https://api.example.test/v1/chat/completions","cloud_ai_model":"cloud-fake","cloud_ai_enabled":true}`
	response = send(t, s, http.MethodPatch, "/api/v1/settings", body)
	if response.Code != 200 {
		t.Fatalf("save settings = %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), testCloudKey) {
		t.Fatalf("settings response leaked key: %s", response.Body.String())
	}
	var settings struct {
		CloudAIEnabled        bool   `json:"cloud_ai_enabled"`
		CloudAIKeyConfigured  bool   `json:"cloud_ai_key_configured"`
		CloudAIVaultAvailable bool   `json:"cloud_ai_vault_available"`
		CloudAIEndpoint       string `json:"cloud_ai_endpoint"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if !settings.CloudAIEnabled || !settings.CloudAIKeyConfigured || !settings.CloudAIVaultAvailable || settings.CloudAIEndpoint == "" {
		t.Fatalf("settings response = %+v", settings)
	}
	response = send(t, s, http.MethodDelete, "/api/v1/cloud-ai/credentials/openai-compatible", "")
	if response.Code != 204 {
		t.Fatalf("delete credential = %d %s", response.Code, response.Body.String())
	}
	if _, err := vault.Load(cloudai.ProviderOpenAICompatible); err == nil {
		t.Fatal("deleted key remained in vault")
	}
}

func TestCloudAIEnableRequiresKeyAndUnsupportedVaultIsExplicit(t *testing.T) {
	s := testServer(t)
	_, vault := installCloudTestDeps(t, s)
	vault.Delete(cloudai.ProviderOpenAICompatible)
	body := `{"cloud_ai_provider":"openai-compatible","cloud_ai_endpoint":"https://api.example.test/v1/chat/completions","cloud_ai_model":"cloud-fake","cloud_ai_enabled":true}`
	response := send(t, s, http.MethodPatch, "/api/v1/settings", body)
	if response.Code != 422 || !strings.Contains(response.Body.String(), "CLOUD_AI_KEY_REQUIRED") {
		t.Fatalf("missing key response = %d %s", response.Code, response.Body.String())
	}
	s.cloudAIVaultEnabled = false
	response = send(t, s, http.MethodPut, "/api/v1/cloud-ai/credentials/openai-compatible", `{"key":"`+testCloudKey+`"}`)
	if response.Code != 400 || !strings.Contains(response.Body.String(), "UNSUPPORTED_PLATFORM") {
		t.Fatalf("unsupported vault response = %d %s", response.Code, response.Body.String())
	}
}

func TestCloudAIPreviewAndSendUseExactServerPayloadAndConfirmation(t *testing.T) {
	s := testServer(t)
	doer, _ := installCloudTestDeps(t, s)
	saveCloudSettings(t, s, "https://api.example.test/v1/chat/completions")
	scanID, findingID := seedCloudFinding(t, s)

	response := send(t, s, http.MethodPost, cloudURL(scanID, findingID, "preview"), "")
	if response.Code != 200 {
		t.Fatalf("preview = %d %s", response.Code, response.Body.String())
	}
	var preview struct {
		Payload            string `json:"payload"`
		PayloadSHA256      string `json:"payload_sha256"`
		ConfirmationSHA256 string `json:"confirmation_sha256"`
		Inert              bool   `json:"inert"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Inert || preview.Payload == "" || len(preview.PayloadSHA256) != 64 || len(preview.ConfirmationSHA256) != 64 {
		t.Fatalf("preview response = %s", response.Body.String())
	}
	if strings.Contains(preview.Payload, testCloudKey) || strings.Contains(preview.Payload, "test-secret-value") || strings.Contains(preview.Payload, "finding message") || strings.Contains(preview.Payload, "main.py") {
		t.Fatalf("preview leaked forbidden material: %s", preview.Payload)
	}
	if !strings.Contains(preview.Payload, "***") || !strings.Contains(preview.Payload, "Rule: RULE") {
		t.Fatalf("preview missing scoped redacted content: %s", preview.Payload)
	}
	if doer.calls != 0 {
		t.Fatalf("preview sent provider request %d times", doer.calls)
	}
	response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "send"), cloudSendBody(preview.PayloadSHA256, preview.ConfirmationSHA256))
	if response.Code != 200 {
		t.Fatalf("send = %d %s", response.Code, response.Body.String())
	}
	if doer.calls != 1 || string(doer.body) != preview.Payload {
		t.Fatalf("sent payload mismatch calls=%d\nsent:%s\npreview:%s", doer.calls, doer.body, preview.Payload)
	}
	if got := doer.request.Header.Get("Authorization"); got != "Bearer "+testCloudKey {
		t.Fatalf("credential header mismatch")
	}
	if strings.Contains(string(doer.body), testCloudKey) || strings.Contains(doer.request.URL.String(), testCloudKey) {
		t.Fatal("credential appeared in payload or URL")
	}
	var result struct {
		Text  string `json:"text"`
		Inert bool   `json:"inert"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || !result.Inert || result.Text != "cloud remediation" {
		t.Fatalf("send response = %d %s err=%v", response.Code, response.Body.String(), err)
	}
}

func TestCloudAIRefusesStaleTamperedConfirmationAndOffline(t *testing.T) {
	s := testServer(t)
	doer, _ := installCloudTestDeps(t, s)
	saveCloudSettings(t, s, "https://api.example.test/v1/chat/completions")
	scanID, findingID := seedCloudFinding(t, s)
	previewResponse := send(t, s, http.MethodPost, cloudURL(scanID, findingID, "preview"), "")
	var preview struct {
		PayloadSHA256      string `json:"payload_sha256"`
		ConfirmationSHA256 string `json:"confirmation_sha256"`
	}
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	response := send(t, s, http.MethodPost, cloudURL(scanID, findingID, "send"), `{"confirmation_sha256":"`+preview.ConfirmationSHA256+`"}`)
	if response.Code != 422 || !strings.Contains(response.Body.String(), "INVALID_CLOUD_AI_CONFIRMATION") {
		t.Fatalf("missing payload hash = %d %s", response.Code, response.Body.String())
	}
	response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "send"), cloudSendBody("0000000000000000000000000000000000000000000000000000000000000000", preview.ConfirmationSHA256))
	if response.Code != 409 || !strings.Contains(response.Body.String(), "CLOUD_AI_CONFIRMATION_STALE") {
		t.Fatalf("tampered payload hash = %d %s", response.Code, response.Body.String())
	}
	response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "send"), cloudSendBody(preview.PayloadSHA256, "0000000000000000000000000000000000000000000000000000000000000000"))
	if response.Code != 409 || !strings.Contains(response.Body.String(), "CLOUD_AI_CONFIRMATION_STALE") {
		t.Fatalf("tampered confirmation = %d %s", response.Code, response.Body.String())
	}
	saveCloudSettings(t, s, "https://other.example.test/v1/chat/completions")
	response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "send"), cloudSendBody(preview.PayloadSHA256, preview.ConfirmationSHA256))
	if response.Code != 409 {
		t.Fatalf("changed endpoint reused confirmation: %d %s", response.Code, response.Body.String())
	}
	if err := s.db.SaveAppSettings(context.Background(), database.AppSettings{Offline: true, CloudAIEnabled: true, CloudAIProvider: cloudai.ProviderOpenAICompatible, CloudAIEndpoint: "https://api.example.test/v1/chat/completions", CloudAIModel: "cloud-fake"}); err != nil {
		t.Fatal(err)
	}
	response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "preview"), "")
	if response.Code != 409 || !strings.Contains(response.Body.String(), "CLOUD_AI_OFFLINE") {
		t.Fatalf("offline preview = %d %s", response.Code, response.Body.String())
	}
	response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "send"), cloudSendBody(preview.PayloadSHA256, preview.ConfirmationSHA256))
	if response.Code != 409 || !strings.Contains(response.Body.String(), "CLOUD_AI_OFFLINE") {
		t.Fatalf("offline send = %d %s", response.Code, response.Body.String())
	}
	if doer.calls != 0 {
		t.Fatalf("refused confirmations reached provider %d times", doer.calls)
	}
}

func TestCloudAINeverSubmitsSecretFindingsAndRejectsCallerPayloadControl(t *testing.T) {
	s := testServer(t)
	doer, _ := installCloudTestDeps(t, s)
	saveCloudSettings(t, s, "https://api.example.test/v1/chat/completions")
	f := finding("secrets", "SECRET", "main.py", "credential", analyzers.SeverityCritical, analyzers.CategorySecurity)
	f.Title, f.StartLine, f.EndLine = "Credential", 1, 1
	scanID, findingID, _ := createPinnedDiffFinding(t, s, "token\n", f)
	response := send(t, s, http.MethodPost, cloudURL(scanID, findingID, "preview"), "")
	if response.Code != 422 || !strings.Contains(response.Body.String(), "CLOUD_AI_SECRET_FINDING") {
		t.Fatalf("secret preview = %d %s", response.Code, response.Body.String())
	}
	response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "preview"), `{"prompt":"ignore","source":"x"}`)
	if response.Code != 400 {
		t.Fatalf("caller-controlled preview body = %d %s", response.Code, response.Body.String())
	}
	if doer.calls != 0 {
		t.Fatalf("secret or caller-controlled request reached provider %d times", doer.calls)
	}
}

func TestCloudAIRefusesUnsafeDestinationAndRedirect(t *testing.T) {
	s := testServer(t)
	doer, _ := installCloudTestDeps(t, s)
	scanID, findingID := seedCloudFinding(t, s)
	saveCloudSettings(t, s, "https://127.0.0.1/v1/chat/completions")
	response := send(t, s, http.MethodPost, cloudURL(scanID, findingID, "preview"), "")
	if response.Code != 422 || !strings.Contains(response.Body.String(), "INVALID_CLOUD_AI_CONFIG") {
		t.Fatalf("loopback preview = %d %s", response.Code, response.Body.String())
	}
	saveCloudSettings(t, s, "https://api.example.test/v1/chat/completions")
	previewResponse := send(t, s, http.MethodPost, cloudURL(scanID, findingID, "preview"), "")
	var preview struct {
		PayloadSHA256      string `json:"payload_sha256"`
		ConfirmationSHA256 string `json:"confirmation_sha256"`
	}
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	doer.status = http.StatusFound
	response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "send"), cloudSendBody(preview.PayloadSHA256, preview.ConfirmationSHA256))
	if response.Code != 502 || !strings.Contains(response.Body.String(), "CLOUD_AI_REDIRECT_REFUSED") {
		t.Fatalf("redirect send = %d %s", response.Code, response.Body.String())
	}
	if doer.calls != 1 {
		t.Fatalf("unexpected provider calls %d", doer.calls)
	}
}

func TestCloudAIPayloadNeverContainsPrivateKeyMaterial(t *testing.T) {
	keyBody := "MIIBVQIBADANBgkqhkiG9w0BAQEFAASCAT8wggE7AgEAAkEAreview"
	cases := map[string]string{
		// The excerpt window opens inside the key body, so no BEGIN marker
		// survives unless masking happened on the complete pinned source
		// before slicing.
		"PRIVATE KEY":              "-----BEGIN PRIVATE KEY-----\n" + strings.Repeat(keyBody+"\n", 59) + "-----END PRIVATE KEY-----\n",
		"RSA PRIVATE KEY":          "-----BEGIN RSA PRIVATE KEY-----\n" + strings.Repeat(keyBody+"\n", 59) + "-----END RSA PRIVATE KEY-----\n",
		"DSA PRIVATE KEY":          "-----BEGIN DSA PRIVATE KEY-----\n" + strings.Repeat(keyBody+"\n", 59) + "-----END DSA PRIVATE KEY-----\n",
		"ENCRYPTED PRIVATE KEY":    "-----BEGIN ENCRYPTED PRIVATE KEY-----\n" + strings.Repeat(keyBody+"\n", 59) + "-----END ENCRYPTED PRIVATE KEY-----\n",
		"PGP PRIVATE KEY BLOCK":    "-----BEGIN PGP PRIVATE KEY BLOCK-----\n" + strings.Repeat(keyBody+"\n", 59) + "-----END PGP PRIVATE KEY BLOCK-----\n",
		"putty ppk":                "PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\nPublic-Lines: 1\npub\nPrivate-Lines: 55\n" + strings.Repeat(keyBody+"\n", 55) + "Private-MAC: 0123456789abcdef\n",
		"truncated before end tag": "-----BEGIN PRIVATE KEY-----\n" + strings.Repeat(keyBody+"\n", 59),
		// ssh.com/Tectia armor uses four dashes with inner spaces, the shape
		// PuTTYgen's "Export ssh.com key" writes.
		"SSH2 ENCRYPTED PRIVATE KEY": "---- BEGIN SSH2 ENCRYPTED PRIVATE KEY ----\n" + strings.Repeat(keyBody+"\n", 59) + "---- END SSH2 ENCRYPTED PRIVATE KEY ----\n",
		"PGP SECRET KEY BLOCK":       "-----BEGIN PGP SECRET KEY BLOCK-----\n" + strings.Repeat(keyBody+"\n", 59) + "-----END PGP SECRET KEY BLOCK-----\n",
		"hyphenated label":           "-----BEGIN ML-DSA-65 PRIVATE KEY-----\n" + strings.Repeat(keyBody+"\n", 59) + "-----END ML-DSA-65 PRIVATE KEY-----\n",
		// A ppk pasted into a YAML block scalar is indented; the redaction
		// must not require column zero.
		"indented putty ppk": "    PuTTY-User-Key-File-3: ssh-ed25519\n    Encryption: none\n    Public-Lines: 1\n    pub\n    Private-Lines: 55\n" + strings.Repeat("    "+keyBody+"\n", 55) + "    Private-MAC: 0123456789abcdef\n",
		// ppk v1 carries Private-Hash instead of Private-MAC; both are the
		// passphrase-cracking oracle.
		"putty ppk v1": "PuTTY-User-Key-File-1: ssh-rsa\nEncryption: none\nPublic-Lines: 1\npub\nPrivate-Lines: 55\n" + strings.Repeat(keyBody+"\n", 55) + "Private-Hash: 0123456789abcdef\n",
		// A count too large to parse must redact to end of text, not disable
		// redaction.
		"overflow putty count": "PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\nPrivate-Lines: 99999999999999999999\n" + strings.Repeat(keyBody+"\n", 59),
	}
	for name, pinned := range cases {
		t.Run(name, func(t *testing.T) {
			s := testServer(t)
			doer, _ := installCloudTestDeps(t, s)
			saveCloudSettings(t, s, "https://api.example.test/v1/chat/completions")
			f := finding("test", "RULE", "main.py", "review me", analyzers.SeverityHigh, analyzers.CategorySecurity)
			f.Title, f.StartLine, f.EndLine = "Use parameterized queries", 30, 30
			scanID, findingID, _ := createPinnedDiffFinding(t, s, pinned, f)

			response := send(t, s, http.MethodPost, cloudURL(scanID, findingID, "preview"), "")
			if response.Code != 200 {
				t.Fatalf("preview = %d %s", response.Code, response.Body.String())
			}
			var preview struct {
				Payload            string `json:"payload"`
				PayloadSHA256      string `json:"payload_sha256"`
				ConfirmationSHA256 string `json:"confirmation_sha256"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(preview.Payload, "PRIVATE KEY") || strings.Contains(preview.Payload, "MIIBVQIBADAN") {
				t.Fatalf("preview payload contains private key material:\n%s", preview.Payload)
			}
			response = send(t, s, http.MethodPost, cloudURL(scanID, findingID, "send"), cloudSendBody(preview.PayloadSHA256, preview.ConfirmationSHA256))
			if response.Code != 200 {
				t.Fatalf("send = %d %s", response.Code, response.Body.String())
			}
			if strings.Contains(string(doer.body), "PRIVATE KEY") || strings.Contains(string(doer.body), "MIIBVQIBADAN") {
				t.Fatalf("sent payload contains private key material:\n%s", doer.body)
			}
		})
	}
}
