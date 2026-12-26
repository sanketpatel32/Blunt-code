package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func addAgentPath(_ string, exe string, dry bool, out io.Writer) error {
	// Do not add arbitrary folders such as Downloads to the search path.
	base := os.Getenv("LOCALAPPDATA")
	dir := filepath.Join(base, "Programs", "BluntCode")
	if !filepath.IsAbs(base) || strings.ContainsAny(dir, ";%") || !strings.EqualFold(exe, filepath.Join(dir, "bluntcode.exe")) {
		return errors.New("--path requires the standard Windows installation. For portable copies use the executable's full path")
	}
	access := uint32(registry.QUERY_VALUE)
	if !dry {
		access |= registry.SET_VALUE
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", access)
	if err != nil {
		return err
	}
	defer k.Close()
	value, kind, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		kind = registry.SZ
	} else if err != nil {
		return err
	}
	for _, entry := range filepath.SplitList(value) {
		if strings.EqualFold(filepath.Clean(entry), dir) {
			fmt.Fprintln(out, "Already in user PATH. Restart the terminal.")
			return nil
		}
	}
	fmt.Fprintf(out, "Add %s to user PATH. Sign out and back in to refresh existing applications.\n", dir)
	if dry {
		return nil
	}
	if value != "" && !strings.HasSuffix(value, ";") {
		value += ";"
	}
	if kind == registry.EXPAND_SZ {
		return k.SetExpandStringValue("Path", value+dir)
	}
	return k.SetStringValue("Path", value+dir)
}
