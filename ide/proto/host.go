package proto

// HostStatus answers host.status.
type HostStatus struct {
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

// LogTail is the newest lines of the host's log, oldest first.
type LogTail struct {
	Lines []string `json:"lines"`
}
