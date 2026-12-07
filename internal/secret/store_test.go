package secret

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStoreRoundTripEncryptedFileAndDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider.key")
	store := Store{Path: path}
	value := []byte("sk-test-vault-roundtrip")
	if runtime.GOOS != "windows" {
		if Supported() {
			t.Fatal("non-Windows vault unexpectedly reports support")
		}
		if err := store.Save(value); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("Save = %v, want ErrUnsupported", err)
		}
		if _, err := store.Load(); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("Load = %v, want ErrUnsupported", err)
		}
		if err := store.Delete(); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("Delete = %v, want ErrUnsupported", err)
		}
		return
	}
	if !Supported() {
		t.Fatal("Windows vault reports unsupported")
	}
	if err := store.Save(value); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), string(value)) {
		t.Fatal("vault file contains plaintext credential")
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if string(loaded) != string(value) {
		t.Fatal("vault round trip changed credential")
	}
	if err := store.Delete(); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(); err != nil {
		t.Fatalf("delete missing credential = %v, want idempotent nil", err)
	}
	if _, err := store.Load(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load deleted credential = %v, want os.ErrNotExist", err)
	}
}
