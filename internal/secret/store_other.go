//go:build !windows

package secret

// Supported reports whether this platform has encrypted credential storage.
func Supported() bool { return false }

func protect([]byte) ([]byte, error) {
	return nil, ErrUnsupported
}
func unprotect([]byte) ([]byte, error) {
	return nil, ErrUnsupported
}
