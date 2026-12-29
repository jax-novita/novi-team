//go:build !windows

package local

import "os"

func private(path string) error { return os.Chmod(path, 0600) }
