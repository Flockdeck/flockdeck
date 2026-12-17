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

// RemoteState answers remote.get: remote access and the relay account. The
// host holds no payment details; billing and sign-on are the relay's pages.
type RemoteState struct {
	Enabled   bool   `json:"enabled"`
	Connected bool   `json:"connected"`
	Relay     string `json:"relay"`
	// DefaultRelay is the relay used when none is chosen, for Settings to
	// name and go back to. From minor 21.
	DefaultRelay string `json:"defaultRelay,omitempty"`
	ClientOrigin string `json:"clientOrigin"` // where the browser client is served
	// ClientQR is ClientOrigin as a QR code, while remote access is on, for a
	// phone to open the remote page: one row per string, '1' for dark.
	ClientQR []string `json:"clientQR,omitempty"`
	Error    string   `json:"error,omitempty"`
	// Verify is set while the relay waits for the person to verify an email
	// before it makes an account.
	Verify *RemoteVerify `json:"verify,omitempty"`
	// Local means this connection is on the computer itself, so it may turn
	// remote access on and change the relay.
	Local bool `json:"local"`
	// Account is absent before this host has registered, or when the relay
	// could not be asked; AccountError then says why.
	Account      *RelayAccount `json:"account,omitempty"`
	AccountError string        `json:"accountError,omitempty"`
}

// RemoteVerify is a registration waiting on an email. The address is typed on
// the relay's page and never reaches the host.
type RemoteVerify struct {
	URL       string `json:"url"`       // the relay's page to open
	MatchCode string `json:"matchCode"` // what to enter on the page the emailed link opens
	Expires   string `json:"expires"`   // RFC 3339
}

// RelayAccount is what the relay says of this host's account.
type RelayAccount struct {
	Email      string `json:"email,omitempty"` // masked by the relay
	Plan       string `json:"plan,omitempty"`
	Subscribed bool   `json:"subscribed"`
	Desktops   int    `json:"desktops"`
}

// RemoteSetParams turns remote access on or off. An empty Relay keeps the one
// in use. Join (a code from a machine already on the account) and Invite are
// used only to register with a relay that wants one, and are not kept.
type RemoteSetParams struct {
	Enabled bool   `json:"enabled"`
	Relay   string `json:"relay,omitempty"`
	Join    string `json:"join,omitempty"`
	Invite  string `json:"invite,omitempty"`
}

// BillingLinkParams asks for the relay's subscribe or billing page. Open has
// the host open it in this computer's browser, which only a connection from
// this computer can ask for.
type BillingLinkParams struct {
	Open bool `json:"open"`
}

// BillingLink answers remote.billingLink. The URL signs its holder in until it
// is used or expires, so it goes to a browser and nowhere else. It is absent
// when the host opened the page itself.
type BillingLink struct {
	URL       string `json:"url,omitempty"`
	Opened    bool   `json:"opened"`
	ExpiresAt string `json:"expiresAt"` // RFC 3339
}

// Desktop is a computer on the relay account. Self is this computer. LastSeen
// is RFC 3339, and empty when the relay has not seen it.
type Desktop struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Online   bool   `json:"online"`
	Self     bool   `json:"self"`
	LastSeen string `json:"lastSeen,omitempty"`
}

// DesktopList answers remote.desktops.
type DesktopList struct {
	Desktops []Desktop `json:"desktops"`
}

// RemoveDesktopParams names the desktop remote.removeDesktop takes off the
// account. Only that desktop goes, never the ones it added.
type RemoveDesktopParams struct {
	ID string `json:"id"`
}

// RemovedDesktop answers remote.removeDesktop. Left is set when the desktop was
// this computer: its credential is gone and remote access is off, and a device
// that asked through the relay is disconnected after this answer.
type RemovedDesktop struct {
	Left bool `json:"left"`
}

// JoinCode answers remote.joinCode: a code that puts another computer on this
// account when it turns remote access on.
type JoinCode struct {
	Code      string `json:"code"`
	ExpiresAt string `json:"expiresAt"` // RFC 3339
	// QR is the code as a QR code, for a phone to carry it to the other
	// desktop: one row per string, '1' for dark.
	QR []string `json:"qr,omitempty"`
}

// DeleteAccountParams asks remote.deleteAccount to delete the relay account.
// Confirm is what the person typed, which must be "delete".
type DeleteAccountParams struct {
	Confirm string `json:"confirm"`
}

// AccountDeleted answers remote.deleteAccount with how many desktops went with
// the account. This computer's credential is gone and remote access is off,
// and a device that asked through the relay is disconnected after this answer.
type AccountDeleted struct {
	Desktops int `json:"desktops"`
}

// OwnersOnly keeps host.update to Owner connections, as host.updateStatus
// is.
func (UpdateStatus) OwnersOnly() bool { return true }

// UpdateStatus answers host.updateStatus and the update methods.
type UpdateStatus struct {
	Current string `json:"current"`
	// Versions are the releases there are, newest first.
	Versions  []string `json:"versions"`
	Latest    string   `json:"latest,omitempty"`
	Available bool     `json:"available"`
	CheckedAt string   `json:"checkedAt,omitempty"`
	// Phase is idle, checking, installing, waiting (for sessions to finish) or
	// restarting.
	Phase string `json:"phase"`
	// Staged is downloaded and verified, and goes in at the next restart.
	Staged string `json:"staged,omitempty"`
	Error  string `json:"error,omitempty"`
	// Working is how many sessions a restart now would interrupt, and Open how
	// many there are.
	Working int `json:"working"`
	Open    int `json:"open"`
	// Local means this connection may quit the host.
	Local bool `json:"local"`
}

// InstallParams installs a version and restarts. An empty Version means the
// newest. WhenIdle waits until no session is working.
type InstallParams struct {
	Version  string `json:"version,omitempty"`
	WhenIdle bool   `json:"whenIdle,omitempty"`
}

// Autostart answers host.autostart and host.setAutostart: whether the host
// starts in the background when the user signs in to its computer. Local says
// the call came from that computer, where alone it can be turned on.
type Autostart struct {
	On    bool `json:"on"`
	Local bool `json:"local"`
}

// AutostartParams turns starting at sign-in on or off.
type AutostartParams struct {
	On bool `json:"on"`
}

// RestartParams restarts the host, or with Cancel stops waiting to.
type RestartParams struct {
	WhenIdle bool `json:"whenIdle,omitempty"`
	Cancel   bool `json:"cancel,omitempty"`
}

// DoctorStatus is how one check of the computer came out.
type DoctorStatus string

const (
	DoctorOK   DoctorStatus = "ok"
	DoctorWarn DoctorStatus = "warn"
	DoctorFail DoctorStatus = "fail"
)

// DoctorCheck is one line of the report. Fix says what to do, and is set for
// every warn and fail.
type DoctorCheck struct {
	Name   string       `json:"name"`
	Status DoctorStatus `json:"status"`
	Detail string       `json:"detail"`
	Fix    string       `json:"fix,omitempty"`
}

// DoctorReport answers host.doctor, and is what flockdeck doctor --json
// prints. It holds no secret, token or account email.
type DoctorReport struct {
	Version string        `json:"version"`
	OS      string        `json:"os"`
	Arch    string        `json:"arch"`
	Checks  []DoctorCheck `json:"checks"`
}
