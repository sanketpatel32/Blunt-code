package analyzers

import (
	"bytes"
	"errors"
	"io"
	"os"
)

const MaxSourceBytes = 2 << 20

// ReadSource reads one regular file beneath the workspace, even if a
// symlink is swapped in after discovery. Bound both stat and the read.
func ReadSource(root *os.Root, rel string) ([]byte, error) {
	info, err := root.Stat(rel)
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxSourceBytes {
		return nil, errors.New("file unavailable or too large")
	}
	file, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxSourceBytes+1))
	if len(data) > MaxSourceBytes {
		return nil, errors.New("file too large")
	}
	return bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), err
}
