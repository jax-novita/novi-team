package local

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestReplaceAndLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.json")
	for _, value := range []string{"first", "replacement"} {
		if err := Write(path, []byte(value)); err != nil {
			t.Fatal(err)
		}
		data, err := Read(path)
		if err != nil || string(data) != value {
			t.Fatal("bad replacement")
		}
	}
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("mode")
	}
	if err = Write(filepath.Join(path, "bad"), nil); err == nil {
		t.Fatal("invalid parent")
	}
	if err = Write(dir, []byte("bad")); err == nil {
		t.Fatal("replaced directory")
	}
	if _, err = Lock(context.Background(), path, "auth"); err == nil {
		t.Fatal("invalid lock parent")
	}
	unlock, err := Lock(context.Background(), dir, "auth")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err = Lock(ctx, dir, "auth"); err == nil {
		t.Fatal("acquired busy lock")
	}
}

func TestInvalidState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	if _, err := Read(path); !os.IsNotExist(err) {
		t.Fatal("expected missing file")
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("accepted directory")
	}
	if err := Write(path, make([]byte, 1024*1024+1)); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err == nil {
		t.Fatal("accepted oversized file")
	}
	if err := private(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing file mode update")
	}
}
