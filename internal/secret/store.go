// Package secret stores small local credentials. Platform implementations
// must encrypt at rest; callers never receive a usable filename by default.
package secret

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrUnsupported marks platforms without encrypted credential storage. G3
// treats it as an explicit feature unavailability signal rather than silently
// falling back to plaintext.
var ErrUnsupported = errors.New("credential storage is only supported on Windows")

type Store struct{ Path string }

func (s Store) Load() ([]byte, error) {
	if !Supported() {
		return nil, ErrUnsupported
	}
	if s.Path == "" {
		return nil, fmt.Errorf("credential storage path is required")
	}
	b, err := os.ReadFile(s.Path)
	if err != nil {
		return nil, err
	}
	return unprotect(b)
}

func (s Store) Save(value []byte) error {
	if !Supported() {
		return ErrUnsupported
	}
	if s.Path == "" {
		return fmt.Errorf("credential storage path is required")
	}
	b, err := protect(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	tmp := s.Path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

func (s Store) Delete() error {
	if !Supported() {
		return ErrUnsupported
	}
	if s.Path == "" {
		return fmt.Errorf("credential storage path is required")
	}
	if err := os.Remove(s.Path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
