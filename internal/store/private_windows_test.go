package store

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// A state folder other accounts can read, as a redirected or shared folder
// may be, is not private, and is narrowed to the user, the system and the
// administrators, the user still able to write in it.
func TestAStateFolderOthersCanReadIsNarrowed(t *testing.T) {
	dir := t.TempDir()
	if private, err := Private(dir); err != nil || !private {
		t.Fatalf("a temporary folder: private %t, %v", private, err)
	}
	letEveryoneRead(t, dir)
	if private, err := Private(dir); err != nil || private {
		t.Fatalf("with Everyone let in: private %t, %v", private, err)
	}
	makePrivate(dir)
	if private, err := Private(dir); err != nil || !private {
		t.Fatalf("after narrowing: private %t, %v", private, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("x"), 0o600); err != nil {
		t.Fatalf("the user cannot write in it: %v", err)
	}
}

func letEveryoneRead(t *testing.T, dir string) {
	t.Helper()
	everyone, err := windows.CreateWellKnownSid(windows.WinWorldSid)
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	old, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_READ,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee:           windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_WELL_KNOWN_GROUP, TrusteeValue: windows.TrusteeValueFromSID(everyone)},
	}}, old)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}
