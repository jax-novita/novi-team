//go:build !windows

package local

import "os"

func private(path string) error { return os.Chmod(path, 0600) }

func openRead(path string) (*os.File, error) { return os.Open(path) }

func replace(src, dst string) error { return os.Rename(src, dst) }
