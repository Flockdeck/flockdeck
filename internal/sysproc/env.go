package sysproc

// NoCwdSearch in a child's environment keeps Windows' cmd.exe from running a
// program found in the working folder: an npm shim's bare `node`, say.
const NoCwdSearch = "NoDefaultCurrentDirectoryInExePath=1"
