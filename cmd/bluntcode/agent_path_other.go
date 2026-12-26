//go:build !windows

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func addAgentPath(home, exe string, dry bool, out io.Writer) error {
	dir := filepath.Join(home, ".local", "bin")
	path := filepath.Join(dir, "bluntcode")
	fmt.Fprintf(out, "Link %s to %s. Make sure ~/.local/bin is on PATH.\n", path, exe)
	if target, err := os.Readlink(path); err == nil && target == exe {
		return nil
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("will not replace %s", path)
	}
	if dry {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return os.Symlink(exe, path)
}
