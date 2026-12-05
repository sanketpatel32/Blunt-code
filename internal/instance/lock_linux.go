//go:build linux

package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

var ErrAlreadyRunning = errors.New("another Blunt Code instance is already running for this data directory")

const lockFileName = ".instance.lock"

type Guard struct{ file *os.File }

func Acquire(dataDir string) (*Guard, error) {
	file, err := os.OpenFile(filepath.Join(dataDir, lockFileName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open single-instance lock: %w", err)
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("acquire single-instance lock: %w", err)
	}
	return &Guard{file: file}, nil
}

func (g *Guard) Close() error {
	if g == nil || g.file == nil {
		return nil
	}
	file := g.file
	g.file = nil
	return file.Close()
}
