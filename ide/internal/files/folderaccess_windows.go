package files

import "golang.org/x/sys/windows/registry"

// Controlled folder access is set in Windows Security, or by policy, which
// wins. 1 blocks untrusted programs from changing files in protected folders
// such as Documents and Desktop; 0 is off, 2 only audits, and 3 and 4 guard
// the disk's boot sectors alone.
var folderAccessKeys = []string{
	`SOFTWARE\Policies\Microsoft\Windows Defender\Windows Defender Exploit Guard\Controlled Folder Access`,
	`SOFTWARE\Microsoft\Windows Defender\Windows Defender Exploit Guard\Controlled Folder Access`,
}

// folderAccessBlocks says whether Windows' controlled folder access is on,
// so that a write it refused can say why.
func folderAccessBlocks() bool {
	for _, path := range folderAccessKeys {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetIntegerValue("EnableControlledFolderAccess")
		k.Close()
		if err == nil {
			return v == 1
		}
	}
	return false
}
