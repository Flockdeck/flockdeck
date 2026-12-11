package secure

import (
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The host keys let whoever reads them act as the host. Their folder takes no
// access from the folders above it, and it and the keys in it let in the user
// alone: not Administrators, not SYSTEM, not other users.
func TestTheHostKeysAreTheUsersAlone(t *testing.T) {
	dir := t.TempDir()
	if _, err := EnsureHostIdentity(dir); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(dir, identityDir)
	for _, path := range []string{keys, filepath.Join(keys, mldsaFile), filepath.Join(keys, edFile)} {
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if path == keys {
			if control, _, err := sd.Control(); err != nil || control&windows.SE_DACL_PROTECTED == 0 {
				t.Errorf("%s takes access from the folders above it: %v", path, err)
			}
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if dacl.AceCount == 0 {
			t.Errorf("%s has no entries", path)
		}
		for i := range uint32(dacl.AceCount) {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(dacl, i, &ace); err != nil {
				t.Fatal(err)
			}
			if sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)); !sid.Equals(user.User.Sid) {
				t.Errorf("%s lets in %s", path, sid)
			}
		}
	}
}
