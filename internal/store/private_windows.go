package store

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// read is what lets an account read a folder's files or list it.
const read = windows.FILE_READ_DATA | windows.GENERIC_READ | windows.GENERIC_ALL | windows.FILE_GENERIC_READ

// trusted are the accounts that may read the state directory besides the
// user: the system, which backs it up and indexes it, and the computer's
// administrators, who can take any file anyway. A user profile has these.
var trusted = []windows.WELL_KNOWN_SID_TYPE{
	windows.WinLocalSystemSid,
	windows.WinBuiltinAdministratorsSid,
	windows.WinCreatorOwnerSid,
}

// Private reports whether only the user, and the system and administrators
// a profile lets in, can read dir. Another account allowed to read it, as a
// redirected or shared folder may allow, makes it not private.
func Private(dir string) (bool, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false, err
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false, err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return false, err
	}
	if dacl == nil {
		return false, nil // no list at all lets everyone in
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return false, err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Mask&read == 0 {
			continue
		}
		if sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)); !sid.Equals(user.User.Sid) && !isTrusted(sid) {
			return false, nil
		}
	}
	return true, nil
}

func isTrusted(sid *windows.SID) bool {
	for _, t := range trusted {
		if sid.IsWellKnown(t) {
			return true
		}
	}
	return false
}

// narrow gives dir, and what is made in it, a list of the user, the system
// and the administrators, taking nothing from the folders above it.
func narrow(dir string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	entries := []windows.EXPLICIT_ACCESS{allow(windows.TRUSTEE_IS_USER, user.User.Sid)}
	for _, t := range trusted[:2] {
		sid, err := windows.CreateWellKnownSid(t)
		if err != nil {
			return err
		}
		entries = append(entries, allow(windows.TRUSTEE_IS_WELL_KNOWN_GROUP, sid))
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func allow(kind windows.TRUSTEE_TYPE, sid *windows.SID) windows.EXPLICIT_ACCESS {
	return windows.EXPLICIT_ACCESS{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee:           windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: kind, TrusteeValue: windows.TrusteeValueFromSID(sid)},
	}
}
