package local

import (
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestPrivateACL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private")
	if err := Write(path, []byte("canary")); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl.AceCount != 1 {
		t.Fatal("expected exactly one ACE")
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err = windows.GetAce(acl, 0, &ace); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatal("ACL inherits access")
	}
	if !user.User.Sid.Equals((*windows.SID)(unsafe.Pointer(&ace.SidStart))) || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
		t.Fatal("not an owner allow ACL")
	}
	t.Log("one protected access grant on private file")
}

func TestSharingViolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := Write(path, []byte("original")); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Read(path); err == nil {
		t.Error("shared a locked file")
	}
	if err = Write(path, []byte("unexpected")); err == nil {
		t.Error("replaced a locked file")
	}
	if err = windows.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	raw, err := Read(path)
	if err != nil || string(raw) != "original" {
		t.Fatal("atomic write damaged original")
	}
}
