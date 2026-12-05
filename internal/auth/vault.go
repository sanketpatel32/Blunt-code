package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"bluntcode/internal/forge"
	"bluntcode/internal/secret"
)

var ErrNoStoredCredential = errors.New("no stored credential")

// Vault is the host credential persistence boundary used by the chain. The
// production implementation encrypts every value before it reaches disk;
// tests substitute an in-memory implementation so they never inspect a real
// user vault.
type Vault interface {
	Load(host forge.Host) (Credential, error)
	Save(host forge.Host, credential Credential) error
	Delete(host forge.Host) error
}

// FileVault stores one encrypted file per forge host under the Blunt Code
// data directory. Filenames are selected only for the two supported hosts, so
// a host value can never become a path traversal primitive.
type FileVault struct {
	Dir string
}

func NewFileVault(dataDir string) FileVault {
	return FileVault{Dir: filepath.Join(dataDir, "credentials")}
}

func (v FileVault) path(host forge.Host) (string, error) {
	name := ""
	switch host {
	case "github.com":
		name = "github.com.dpapi"
	case "bitbucket.org":
		name = "bitbucket.org.dpapi"
	default:
		return "", fmt.Errorf("unsupported forge host %q", host)
	}
	return filepath.Join(v.Dir, name), nil
}

type vaultEnvelope struct {
	Version int    `json:"version"`
	Host    string `json:"host"`
	Kind    Kind   `json:"kind"`
	Email   string `json:"email,omitempty"`
	Token   string `json:"token"`
}

func (v FileVault) Load(host forge.Host) (Credential, error) {
	path, err := v.path(host)
	if err != nil {
		return Credential{}, err
	}
	raw, err := (secret.Store{Path: path}).Load()
	if err != nil {
		if os.IsNotExist(err) {
			return Credential{}, fmt.Errorf("%s: %w", host, ErrNoStoredCredential)
		}
		return Credential{}, fmt.Errorf("load encrypted %s credential: %w", host, err)
	}
	defer zeroBytes(raw)
	var envelope vaultEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return Credential{}, fmt.Errorf("stored %s credential is not valid JSON", host)
	}
	if envelope.Version != 1 || envelope.Host != string(host) {
		return Credential{}, fmt.Errorf("stored credential does not belong to %s", host)
	}
	credential := Credential{
		Host:   forge.Host(envelope.Host),
		Kind:   envelope.Kind,
		Email:  envelope.Email,
		Token:  envelope.Token,
		Source: SourceVault,
	}
	if err := credential.Validate(); err != nil {
		return Credential{}, fmt.Errorf("stored %s credential is invalid: %w", host, err)
	}
	return credential, nil
}

func (v FileVault) Save(host forge.Host, credential Credential) error {
	path, err := v.path(host)
	if err != nil {
		return err
	}
	credential.Host = host
	credential.Source = SourceVault
	if err := credential.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(vaultEnvelope{
		Version: 1,
		Host:    string(credential.Host),
		Kind:    credential.Kind,
		Email:   credential.Email,
		Token:   credential.Token,
	})
	if err != nil {
		return fmt.Errorf("encode credential envelope: %w", err)
	}
	defer zeroBytes(raw)
	if err := (secret.Store{Path: path}).Save(raw); err != nil {
		return fmt.Errorf("save encrypted %s credential: %w", host, err)
	}
	return nil
}

func (v FileVault) Delete(host forge.Host) error {
	path, err := v.path(host)
	if err != nil {
		return err
	}
	if err := (secret.Store{Path: path}).Delete(); err != nil {
		return fmt.Errorf("delete encrypted %s credential: %w", host, err)
	}
	return nil
}

func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
