package proto

// HelloParams is the first request on a connection.
type HelloParams struct {
	Major         int    `json:"major"`
	Minor         int    `json:"minor"`
	ClientVersion string `json:"clientVersion"`
}

// EventsWantParams names the events a connection reads. Until it sends them
// it gets every event; after, only those named. A phone reads none of the
// editor's, for one.
type EventsWantParams struct {
	Events []string `json:"events"`
}

// HelloResult tells the client what it is connected to.
type HelloResult struct {
	Major   int    `json:"major"`
	Minor   int    `json:"minor"`
	Version string `json:"version"`
	Role    Role   `json:"role"`
	Machine string `json:"machine"`
}

// IDParams names one project, session or terminal.
type IDParams struct {
	ID string `json:"id"`
}

// RenameParams renames a project or session.
type RenameParams struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SessionQueueParams queues the prompt typed into the session once Claude
// waits at its prompt. Empty text takes the queued prompt away.
type SessionQueueParams struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// Was is the queued prompt the client saw, which Text replaces or adds
	// to. Set, the host refuses with CodeConflict when the queued prompt is
	// no longer that: another device changed it, or it was sent. A host
	// before Minor 20 has no Was.
	Was *string `json:"was,omitempty"`
}

// SessionPinParams pins a session to the top of the lists, or unpins it.
type SessionPinParams struct {
	ID     string `json:"id"`
	Pinned bool   `json:"pinned"`
}

// ProjectParams names a project.
type ProjectParams struct {
	ProjectID string `json:"projectId"`
}

// ProjectList is the open and remembered projects.
type ProjectList struct {
	Projects []Project `json:"projects"`
}

// ProjectOpenParams opens the folder at Path.
type ProjectOpenParams struct {
	Path string `json:"path"`
}

// BrowseParams names a folder on the host to list; empty is the home folder.
type BrowseParams struct {
	Path string `json:"path,omitempty"`
}

// BrowseResult is the folders in Path, by name, for choosing a project
// folder. Parent is empty at the top of a drive. Truncated means more folders
// were there than were listed.
type BrowseResult struct {
	Path      string   `json:"path"`
	Parent    string   `json:"parent,omitempty"`
	Folders   []string `json:"folders"`
	Truncated bool     `json:"truncated,omitempty"`
}

// CheckoutParams names a working tree.
type CheckoutParams struct {
	ProjectID string `json:"projectId"`
	// Repo is the git repository the request acts on, as a path relative to
	// the project folder with forward slashes. Empty means the project
	// folder itself, which is the only repository of a single-repo project.
	Repo     string `json:"repo,omitempty"`
	Checkout string `json:"checkout,omitempty"` // empty means Repo's main working tree
}

// ScratchCheckout, as CheckoutParams.Checkout with no Repo, names the
// project's scratch files: a folder the host keeps in its own data directory,
// outside every checkout. The files methods and the language servers take
// it; git, terminals and the rest refuse it.
const ScratchCheckout = "scratch"

// OwnersOnly reports whether an event about the checkout is for Owner
// connections only: one about scratch files, which a Watch device never reads.
func (c CheckoutParams) OwnersOnly() bool { return c.Checkout == ScratchCheckout }

// RepoParams names one repository of a project, as CheckoutParams.Repo does.
type RepoParams struct {
	ProjectID string `json:"projectId"`
	Repo      string `json:"repo,omitempty"`
}

// Checkout is the repository's main working tree.
func (p RepoParams) Checkout() CheckoutParams {
	return CheckoutParams{ProjectID: p.ProjectID, Repo: p.Repo}
}

// Repo is a git repository in a project folder.
type Repo struct {
	// Path is relative to the project folder, with forward slashes; empty
	// for the project folder itself.
	Path string `json:"path"`
	// Branch is the branch checked out in its main working tree, empty when
	// detached.
	Branch string `json:"branch"`
}

// RepoList is a project's repositories, the project folder's own first.
// A project folder that is a repository has only that one.
type RepoList struct {
	Repos []Repo `json:"repos"`
}

// Target is the working tree a request names. A params type that embeds
// CheckoutParams has it too, so code can take the checkout of any of them.
func (p CheckoutParams) Target() CheckoutParams { return p }

// PathParams names a path inside a checkout. Paths in the API are relative to
// the checkout, use forward slashes and may not leave it.
type PathParams struct {
	CheckoutParams
	Path string `json:"path"`
}

// EntryKind is what a directory entry is.
type EntryKind string

// Entry kinds.
const (
	KindFile    EntryKind = "file"
	KindDir     EntryKind = "dir"
	KindSymlink EntryKind = "symlink"
)

// Entry is one name in a directory. Target is KindDir for a link to a folder
// inside the checkout, which can be listed through the link.
type Entry struct {
	Name   string    `json:"name"`
	Kind   EntryKind `json:"kind"`
	Size   int64     `json:"size"`
	Target EntryKind `json:"target,omitempty"`
}

// TreeResult is one directory's entries. Truncated means the directory holds
// more than are listed.
type TreeResult struct {
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}

// NamesResult is every file of a checkout that git does not ignore.
type NamesResult struct {
	Paths     []string `json:"paths"`
	Truncated bool     `json:"truncated"`
}

// FindParams finds the files of a checkout for the command box: those whose
// path has the letters of Query in order, whatever their case. They arrive on
// the returned stream as one JSON string per line, the files git tracks
// first; resetting the stream stops it. Since minor 7.
type FindParams struct {
	CheckoutParams
	Query string `json:"query"`
}

// ReadParams reads a file. Have is the version the client holds, if any.
type ReadParams struct {
	PathParams
	Have string `json:"have,omitempty"`
}

// ReadResult announces a file whose bytes follow on Stream. Version is the
// lowercase hex SHA-256 of the contents, so a client that saved a file knows
// its new version. Same means the version is the one the client said it has:
// no stream is opened, and Stream is 0.
type ReadResult struct {
	Stream  uint32 `json:"stream"`
	Version string `json:"version"`
	Size    int64  `json:"size"`
	Same    bool   `json:"same,omitempty"`
}

// WriteParams saves a file. ExpectedVersion is the version that was read, or
// empty for a file that must not exist yet. The client sends Size bytes on the
// stream the result names and closes it. The host then saves, and ends its own
// direction with a close frame, or with a reset carrying the error.
type WriteParams struct {
	PathParams
	ExpectedVersion string `json:"expectedVersion"`
	Size            int64  `json:"size"`
}

// StreamResult names a stream the host opened.
type StreamResult struct {
	Stream uint32 `json:"stream"`
}

// CreateParams makes a file or folder. A file starts with Content, at most
// MaxNewFileContent bytes.
type CreateParams struct {
	PathParams
	Kind    EntryKind `json:"kind"`
	Content string    `json:"content,omitempty"`
}

// MoveParams renames, moves or copies a path within one checkout.
type MoveParams struct {
	PathParams
	To string `json:"to"`
}

// FolderState is how a file of one compared folder stands in the other.
type FolderState string

// Folder states. Unchecked is a file of the same size in both that was not
// read, the comparison having read its limit.
const (
	FolderAdded     FolderState = "added"
	FolderRemoved   FolderState = "removed"
	FolderChanged   FolderState = "changed"
	FolderUnchecked FolderState = "unchecked"
)

// FolderDiff is how the folder at To differs from the one at Path, by the
// files under them, sorted by path. A file only under Path is removed, one
// only under To is added. Files the same in both are not listed.
type FolderDiff struct {
	Entries []FolderEntry `json:"entries"`
	// Skipped counts the links and special files left out.
	Skipped int `json:"skipped,omitempty"`
	// Truncated is set when more files differ than are listed: at most
	// MaxFolderDiffEntries, and fewer for long paths.
	Truncated bool `json:"truncated,omitempty"`
}

// MaxFolderDiffEntries is the most files a folder comparison lists.
const MaxFolderDiffEntries = 5000

// FolderEntry is a file that differs, by its path under each folder.
type FolderEntry struct {
	Path  string      `json:"path"`
	State FolderState `json:"state"`
}

// SearchParams searches file contents. Results arrive on the returned stream as
// one SearchHit of JSON per line; resetting the stream cancels the search.
type SearchParams struct {
	CheckoutParams
	Query         string `json:"query"`
	CaseSensitive bool   `json:"caseSensitive"`
	// Regex reads the query as an RE2 pattern; WholeWord matches it only
	// between word boundaries (ASCII letters, digits and _).
	Regex     bool `json:"regex,omitempty"`
	WholeWord bool `json:"wholeWord,omitempty"`
	// Mask is the files to look in, as comma-separated globs, those that
	// start with ! leaving files out: "*.go, !vendor/". A glob without a / is
	// matched against the file's name, one with it against the path from the
	// checkout's root, and one that ends in / takes the folder. ** crosses
	// folders. Up to MaxMaskGlobs globs in MaxMaskBytes.
	Mask string `json:"mask,omitempty"`
}

// SearchHit is one matching line. Col is the 1-based column of the first match
// in UTF-16 units. Text is the line, or the part of a long one around the match.
type SearchHit struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
	Text string `json:"text"`
}

// ReplacePreviewParams asks what replacing a search's matches would change.
// With Regex, $1 or ${name} in Replacement is that group of the match, and
// $$ is a $; without it, Replacement is plain text.
type ReplacePreviewParams struct {
	SearchParams
	Replacement string `json:"replacement"`
}

// ReplaceMatch is one match, and the line around it: Before, the matched
// text, then After, each cut short on a long line. With is what replaces it.
// Col is the 1-based column of the match in UTF-16 units.
type ReplaceMatch struct {
	Line   int    `json:"line"`
	Col    int    `json:"col"`
	Before string `json:"before"`
	Text   string `json:"text"`
	After  string `json:"after"`
	With   string `json:"with"`
}

// ReplaceFile is the matches in one file, in order, and the version of the
// file they were found in.
type ReplaceFile struct {
	Path    string         `json:"path"`
	Version string         `json:"version"`
	Matches []ReplaceMatch `json:"matches"`
}

// ReplacePreview is every match, up to MaxReplaceMatches. Truncated says
// there are more, which a later preview shows.
type ReplacePreview struct {
	Files     []ReplaceFile `json:"files"`
	Truncated bool          `json:"truncated"`
}

// ReplacePick is the matches of one file to replace, by their place in the
// preview's list for it, and the version the preview read.
type ReplacePick struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Matches []int  `json:"matches"`
}

// ReplaceParams replaces the matches picked from a preview with the same
// search and replacement.
type ReplaceParams struct {
	ReplacePreviewParams
	Files []ReplacePick `json:"files"`
}

// ReplacedFile is a file that was changed, and how many matches were
// replaced. Before and After are its local history versions either side of
// the replace, when both were kept: restoring Before undoes it.
type ReplacedFile struct {
	Path   string `json:"path"`
	Count  int    `json:"count"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// RefusedFile is a file left as it was, and why.
type RefusedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// ReplaceResult says what became of each file picked.
type ReplaceResult struct {
	Replaced []ReplacedFile `json:"replaced"`
	Refused  []RefusedFile  `json:"refused"`
}

// TermOpenParams starts a shell terminal.
type TermOpenParams struct {
	CheckoutParams
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// Terminal is a terminal the host holds. One PTY has one size.
type Terminal struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
	// SizedBy is the window that set the size last, as it named itself in
	// term.resize. Empty until one has.
	SizedBy string `json:"sizedBy,omitempty"`
}

// TermList is the shells of a project's checkouts, oldest first. A session's
// terminal is not in it.
type TermList struct {
	Terminals []Terminal `json:"terminals"`
}

// TermAttachResult is a stream of a terminal's output, starting with up to
// TermReplaySize bytes of what came before.
type TermAttachResult struct {
	Stream   uint32   `json:"stream"`
	Terminal Terminal `json:"terminal"`
	// Replay is how many of the stream's first bytes are that earlier output.
	Replay int `json:"replay"`
}

// TermInputParams types into a terminal.
type TermInputParams struct {
	ID   string `json:"id"`
	Data string `json:"data"`
}

// TermRenameParams gives a terminal a name, one line of at most 60
// characters, which every window shows in its tab.
type TermRenameParams struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// TermResizeParams sets a terminal's size.
type TermResizeParams struct {
	ID   string `json:"id"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
	// By is an id the window chose for itself. The window that typed last
	// sizes a terminal; the others fit what it chose.
	By string `json:"by,omitempty"`
}

// TermResized says a terminal's size, or the window that sets it, changed.
type TermResized struct {
	ID   string `json:"id"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
	By   string `json:"by,omitempty"`
}

// SessionList is the sessions of the host.
type SessionList struct {
	Sessions []Session `json:"sessions"`
}

// SessionStartParams starts a Claude session. NewBranch, when set, creates a
// worktree on that branch for it.
type SessionStartParams struct {
	CheckoutParams
	Name   string `json:"name,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Model  string `json:"model,omitempty"`
	// Provider is the id of the provider to run on; empty takes the role's,
	// then the project's, then Anthropic.
	Provider       string `json:"provider,omitempty"`
	PermissionMode string `json:"permissionMode,omitempty"`
	Effort         string `json:"effort,omitempty"` // low, medium, high, xhigh or max
	NewBranch      string `json:"newBranch,omitempty"`
	// Repos, with NewBranch, makes the branch in each of these repositories of
	// the project folder, two or more, as a worktree set, and starts the
	// session in the set's folder.
	Repos  []string `json:"repos,omitempty"`
	RoleID string   `json:"roleId,omitempty"`
	Images []string `json:"images,omitempty"` // paths returned by sessions.attachImage
	Cols   int      `json:"cols"`
	Rows   int      `json:"rows"`
	// StartAnyway starts the session though the computer is short of
	// memory, after the user was asked (CodeLowMemory).
	StartAnyway bool `json:"startAnyway,omitempty"`
}

// SessionPreview is the command line sessions.start would run for the same
// params.
type SessionPreview struct {
	Command string `json:"command"`
	// Note is why a start would be refused though the command is right, such
	// as a Claude Code too old for an option.
	Note string `json:"note,omitempty"`
}

// SessionStats is what one running session's process tree is using. CPUPercent
// is the share of one core since the call before, absent on a first call.
type SessionStats struct {
	ID         string `json:"id"`
	Processes  int    `json:"processes"`
	Memory     int64  `json:"memory"` // resident bytes
	CPUPercent *int   `json:"cpuPercent,omitempty"`
}

// SessionStatsList answers sessions.stats. A client asks every 2 seconds while
// it shows the figures, and the host samples only when asked.
type SessionStatsList struct {
	Stats []SessionStats `json:"stats"`
}

// SessionResumeParams resumes an earlier conversation.
type SessionResumeParams struct {
	ProjectID      string `json:"projectId"`
	ConversationID string `json:"conversationId"`
	// Fork starts a new conversation from a copy of this one, which is left
	// as it was. It may be open in another session.
	Fork bool `json:"fork,omitempty"`
	Cols int  `json:"cols"`
	Rows int  `json:"rows"`
	// StartAnyway is SessionStartParams.StartAnyway, for a resume that
	// starts a process.
	StartAnyway bool `json:"startAnyway,omitempty"`
}

// EarlierConversation is a past Claude conversation of a project.
type EarlierConversation struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	UpdatedAt      string `json:"updatedAt"`
}

// SessionSearchParams searches what was said in a project's conversations.
type SessionSearchParams struct {
	ProjectID string `json:"projectId"`
	Query     string `json:"query"`
}

// ConversationMatch is a conversation that said what was searched for, with
// a few lines around the matches, each starting with who said it.
type ConversationMatch struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	UpdatedAt      string `json:"updatedAt"`
	// SessionID is the session that holds the conversation, if one does.
	SessionID string   `json:"sessionId,omitempty"`
	Snippets  []string `json:"snippets"`
}

// SessionSearchResult answers sessions.search, newest first. More says there
// were more matches than it lists, or that it stopped before reading every
// conversation.
type SessionSearchResult struct {
	Matches []ConversationMatch `json:"matches"`
	More    bool                `json:"more,omitempty"`
}

// TranscriptParams names a conversation of a project.
type TranscriptParams struct {
	ProjectID      string `json:"projectId"`
	ConversationID string `json:"conversationId"`
}

// TranscriptResult streams a conversation as Markdown, with a file name for it.
type TranscriptResult struct {
	Stream uint32 `json:"stream"`
	Size   int64  `json:"size"`
	Name   string `json:"name"`
}

// TurnsParams asks for a page of a conversation's messages, from After, the
// place an earlier page gave as Next. Zero is the start.
type TurnsParams struct {
	ProjectID      string `json:"projectId"`
	ConversationID string `json:"conversationId"`
	After          int64  `json:"after,omitempty"`
}

// Turn is one message of a conversation: who said it, its text, and the
// tools Claude used in it.
type Turn struct {
	Claude bool     `json:"claude,omitempty"`
	Text   string   `json:"text"`
	Tools  []string `json:"tools,omitempty"`
}

// TurnsPage answers sessions.turns: the conversation's title and when it was
// last written, and a page of its messages in order. Next is where the next
// page starts; it is left out after the last page.
type TurnsPage struct {
	Title     string `json:"title"`
	UpdatedAt string `json:"updatedAt"`
	Turns     []Turn `json:"turns"`
	Next      int64  `json:"next,omitempty"`
}

// EarlierList answers sessions.listEarlier.
type EarlierList struct {
	Conversations []EarlierConversation `json:"conversations"`
}

// AttachImageParams uploads an image for a session, up to MaxImageSize. The
// client sends the bytes on the returned stream and closes it.
type AttachImageParams struct {
	ProjectID string `json:"projectId"`
	SessionID string `json:"sessionId,omitempty"` // empty before the session starts
	Name      string `json:"name"`
	Size      int64  `json:"size"`
}

// AttachImageResult is the upload stream and where the image will be.
type AttachImageResult struct {
	Stream uint32 `json:"stream"`
	Path   string `json:"path"`
}

// Change is one changed path. Index and Worktree are the letters of git's
// porcelain v2 status: "." is unchanged and "?" untracked.
type Change struct {
	Path     string `json:"path"`
	From     string `json:"from,omitempty"` // earlier path of a rename
	Index    string `json:"index"`
	Worktree string `json:"worktree"`
	Conflict bool   `json:"conflict"`
}

// StatusResult is a working tree's state.
type StatusResult struct {
	Checkout Checkout `json:"checkout"`
	Head     string   `json:"head"` // commit id, empty before the first commit
	Changes  []Change `json:"changes"`
	Merging  bool     `json:"merging,omitempty"` // a merge is under way
	// MergeMessage is the message git prepared for the merge under way.
	MergeMessage string `json:"mergeMessage,omitempty"`
	// Operation is the git operation under way that stopped part way: a
	// merge, a cherry-pick, a revert or a rebase, or a bisect. Only an
	// Owner is told.
	Operation Operation `json:"operation,omitempty"`
	// Progress is how far a rebase, or a cherry-pick or revert of several
	// commits, has got. Only an Owner is told.
	Progress *OperationProgress `json:"progress,omitempty"`
	// StaleLock is that the repository's index.lock was left by a git that
	// stopped part way, and no git runs now: vcs.unlock removes it. Only an
	// Owner is told.
	StaleLock bool `json:"staleLock,omitempty"`
}

// OperationProgress is where an operation that works through commits
// stopped: the commit, and for a rebase its step of Total; Left is how many
// commits come after it.
type OperationProgress struct {
	Commit  string `json:"commit,omitempty"`
	Subject string `json:"subject,omitempty"`
	Step    int    `json:"step,omitempty"`
	Total   int    `json:"total,omitempty"`
	Left    int    `json:"left"`
}

// Operation is a git operation that can stop part way for conflicts.
type Operation string

const (
	OperationMerge      Operation = "merge"
	OperationCherryPick Operation = "cherry-pick"
	OperationRevert     Operation = "revert"
	OperationRebase     Operation = "rebase"
	// OperationBisect goes on by marking commits, never by vcs.continue;
	// vcs.abort ends it.
	OperationBisect Operation = "bisect"
)

// BisectStartParams starts a bisect between Bad, a commit with the fault
// (HEAD when empty), and Good, one without it.
type BisectStartParams struct {
	CheckoutParams
	Bad  string `json:"bad,omitempty"`
	Good string `json:"good"`
}

// BisectMark is what the commit checked out by a bisect is marked.
type BisectMark string

const (
	BisectGood BisectMark = "good"
	BisectBad  BisectMark = "bad"
	BisectSkip BisectMark = "skip"
)

// BisectMarkParams marks the commit the bisect checked out.
type BisectMarkParams struct {
	CheckoutParams
	Mark BisectMark `json:"mark"`
}

// BisectState is the bisect under way: the commit checked out to test, the
// commits marked, how many are left to look at, and, once found, the first
// bad one. Terms are the words for bad and good, when not those; such a
// bisect is shown but not marked here.
type BisectState struct {
	Active    bool     `json:"active"`
	Current   string   `json:"current,omitempty"`
	Bad       string   `json:"bad,omitempty"`
	Good      []string `json:"good"`
	Skipped   []string `json:"skipped"`
	Remaining int      `json:"remaining"`
	FirstBad  string   `json:"firstBad,omitempty"`
	Terms     []string `json:"terms,omitempty"`
}

// ResetMode is what a reset leaves of the commits it takes off the branch:
// their changes staged (soft) or in the working tree only (mixed), which
// leave the files as they are, or nothing (hard), which makes the files the
// commit's and drops uncommitted changes too.
type ResetMode string

const (
	ResetSoft  ResetMode = "soft"
	ResetMixed ResetMode = "mixed"
	ResetHard  ResetMode = "hard"
)

// ResetPreviewParams asks what a reset of the checkout's branch to Commit
// would take away, while HEAD is ExpectedHead.
type ResetPreviewParams struct {
	CheckoutParams
	Commit       string `json:"commit"`
	ExpectedHead string `json:"expectedHead"`
}

// ResetPreview is what a reset takes away: Commits leave the branch, of which
// Unique are on no other branch, tag or remote branch; a hard reset also
// drops the uncommitted changes to FilesTotal files, the first of them named
// in Files.
type ResetPreview struct {
	Branch     string   `json:"branch"`
	Commits    int      `json:"commits"`
	Unique     int      `json:"unique"`
	Files      []string `json:"files"`
	FilesTotal int      `json:"filesTotal"`
}

// ResetParams moves the checkout's branch back to Commit, which HEAD must
// hold. It is refused with a conflict when HEAD is no longer ExpectedHead.
type ResetParams struct {
	CheckoutParams
	Commit       string    `json:"commit"`
	Mode         ResetMode `json:"mode"`
	ExpectedHead string    `json:"expectedHead"`
}

// DiffParams asks for the diff of one path: HEAD to the working tree, with
// Staged HEAD to the index, and with Unstaged the index to the working tree.
// With Commit, it is what that commit changed in the path, from its first
// parent, and the other two are not read.
type DiffParams struct {
	PathParams
	Staged   bool   `json:"staged"`
	Unstaged bool   `json:"unstaged,omitempty"`
	Commit   string `json:"commit,omitempty"`
}

// LogParams asks for commits, newest first: those of Ref (a branch or a commit
// id, HEAD when empty), and with Path only those that changed it, following it
// through renames. Limit is at most MaxLogLimit, and 0 means DefaultLogLimit.
// Cursor is the Next of the page before.
type LogParams struct {
	CheckoutParams
	Ref    string `json:"ref,omitempty"`
	Path   string `json:"path,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	// Author and Text keep only the commits whose author, or whose message,
	// holds them, in any case, as plain text. Each is at most MaxLogFilter.
	Author string `json:"author,omitempty"`
	Text   string `json:"text,omitempty"`
}

// MaxLogFilter is the longest a log's author or text filter may be.
const MaxLogFilter = 200

// Log page sizes.
const (
	DefaultLogLimit = 100
	MaxLogLimit     = 500
)

// CommitInfo is one commit. Date is the author date.
type CommitInfo struct {
	ID      string   `json:"id"`
	Parents []string `json:"parents"`
	Author  string   `json:"author"`
	Email   string   `json:"email"`
	Date    string   `json:"date"`
	Subject string   `json:"subject"`
	// Session names the session that made the commit, when the host saw
	// it do so.
	Session string `json:"session,omitempty"`
}

// LogResult is one page of a log. Next is empty on the last page.
type LogResult struct {
	Commits []CommitInfo `json:"commits"`
	Next    string       `json:"next,omitempty"`
}

// MaxCompareCommits is the most commits a comparison of two branches lists
// of each side.
const MaxCompareCommits = 500

// CompareBranchesParams names two branches, or other refs, to compare.
type CompareBranchesParams struct {
	CheckoutParams
	A string `json:"a"`
	B string `json:"b"`
}

// CompareBranchesResult is the commits in A that B does not have, and those
// in B that A does not have, newest first. MoreA and MoreB say a side holds
// more than MaxCompareCommits.
type CompareBranchesResult struct {
	OnlyA []CommitInfo `json:"onlyA"`
	OnlyB []CommitInfo `json:"onlyB"`
	MoreA bool         `json:"moreA,omitempty"`
	MoreB bool         `json:"moreB,omitempty"`
}

// ShowParams names one commit.
type ShowParams struct {
	CheckoutParams
	Commit string `json:"commit"`
}

// MaxCommits is the most commits one cherry-pick or revert applies.
const MaxCommits = 100

// CommitsParams names commits of a checkout, at most MaxCommits, each a
// branch, tag or commit id, in any order.
type CommitsParams struct {
	CheckoutParams
	Commits []string `json:"commits"`
}

// WorktreeDiffParams asks which tracked files of the working tree differ from
// Ref, a branch, tag or commit of at most MaxRefName bytes. With From, one
// of the same kind, it asks which differ between From and Ref instead, and
// reads no working tree (minor 16).
type WorktreeDiffParams struct {
	CheckoutParams
	Ref  string `json:"ref"`
	From string `json:"from,omitempty"`
}

// ApplyPatchParams applies Patch, at most MaxPatch bytes, to the working
// tree. With Check it is only checked, and nothing is written.
type ApplyPatchParams struct {
	CheckoutParams
	Patch string `json:"patch"`
	Check bool   `json:"check,omitempty"`
}

// MaxPatch is the largest patch applied.
const MaxPatch = 512 << 10

// ApplyPatchResult is the files the patch changes, under the checkout.
type ApplyPatchResult struct {
	Files []string `json:"files"`
}

// MaxRefName is the longest ref name taken.
const MaxRefName = 255

// WorktreeDiff is the files that differ, with Commit the id Ref named. Each
// is compared with vcs.fileAt at Commit and the file on disk, or, asked with
// a From, at From (the id it named) and at Commit.
type WorktreeDiff struct {
	Commit    string       `json:"commit"`
	From      string       `json:"from,omitempty"`
	Files     []CommitFile `json:"files"`
	Truncated bool         `json:"truncated,omitempty"`
}

// FileAtParams reads a file as a branch or commit has it. Path is the file's
// name in the checkout now.
type FileAtParams struct {
	PathParams
	Ref string `json:"ref"`
	// Top says Path is from the top of the repository, as a review names a
	// file outside the checkout. No rename is followed.
	Top bool `json:"top,omitempty"`
}

// FileAtResult is the file at Commit, the full id Ref named. Path is its name
// there, which differs from the one asked for when it was renamed since.
// Missing says the commit has no such file, and there is no stream; otherwise
// its Size bytes come on Stream, at most MaxFileSize.
type FileAtResult struct {
	Commit  string `json:"commit"`
	Path    string `json:"path"`
	Missing bool   `json:"missing,omitempty"`
	Stream  uint32 `json:"stream,omitempty"`
	Size    int64  `json:"size"`
}

// CommitFile is one path a commit changed, from its first parent. Status is
// git's letter: A, M, D, R, C or T. From is the earlier path of a rename or copy.
type CommitFile struct {
	Path   string `json:"path"`
	From   string `json:"from,omitempty"`
	Status string `json:"status"`
}

// LineLogParams asks for the history of lines Start to End of a file, counted
// from 1 in the file as it is on disk.
type LineLogParams struct {
	PathParams
	Start int `json:"start"`
	End   int `json:"end"`
}

// LineLogResult is the commits that changed the lines, newest first, each
// with its diff of just those lines. The lines are followed from where the
// last commit has them, Start to End; Uncommitted counts the lines asked for
// that are not committed, which have no history. With every line uncommitted,
// Start and End are 0 and there are no commits.
type LineLogResult struct {
	Start       int `json:"start,omitempty"`
	End         int `json:"end,omitempty"`
	Uncommitted int `json:"uncommitted,omitempty"`
	// RenamedFrom is the file's name in the last commit, when it was
	// renamed since and the rename is not committed.
	RenamedFrom string       `json:"renamedFrom,omitempty"`
	Commits     []LineChange `json:"commits"`
	// Truncated is set when there were more commits, or more text, than sent.
	Truncated bool `json:"truncated,omitempty"`
}

// LineChange is a commit and what it did to the lines.
type LineChange struct {
	CommitInfo
	Diff string `json:"diff"`
}

// BlameResult says which commit last changed each line of a file as it is on
// disk. Ranges cover the file's lines in order from line 1; Commit is an index
// into Commits, or -1 for lines that are not committed. Lines after the last
// range are not committed, or not listed when Truncated is set.
type BlameResult struct {
	Commits   []CommitInfo `json:"commits"`
	Ranges    []BlameRange `json:"ranges"`
	Truncated bool         `json:"truncated,omitempty"`
}

// BlameRange is Count lines from Line, last changed by one commit.
type BlameRange struct {
	Line   int `json:"line"`
	Count  int `json:"count"`
	Commit int `json:"commit"`
}

// CommitDetail is a commit with its whole message and the files it changed.
// Truncated is set when there were more files than are listed.
type CommitDetail struct {
	CommitInfo
	Body      string       `json:"body"`
	Files     []CommitFile `json:"files"`
	Truncated bool         `json:"truncated,omitempty"`
}

// DiffResult is a unified diff. Version names the whole diff read, for
// vcs.hunk.
type DiffResult struct {
	Diff      string `json:"diff"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Version   string `json:"version,omitempty"`
}

// HunkAction is what vcs.hunk does with a hunk.
type HunkAction string

// Hunk actions. Stage and revert take a hunk of the Unstaged diff, unstage one
// of the Staged diff. Revert puts the working tree back to the index.
const (
	HunkStage   HunkAction = "stage"
	HunkUnstage HunkAction = "unstage"
	HunkRevert  HunkAction = "revert"
)

// HunkParams stages, unstages or reverts one hunk of a path's diff: Hunk counts
// the diff's "@@" headings from 0, and Version is the diff's, refused with a
// conflict when the diff has changed since. With Lines, only those added and
// removed lines of the hunk are acted on, and the rest are left as they are.
type HunkParams struct {
	PathParams
	Action  HunkAction `json:"action"`
	Hunk    int        `json:"hunk"`
	Version string     `json:"version"`
	Lines   []DiffLine `json:"lines,omitempty"`
}

// UndoHunkParams takes one hunk of a branch's committed work back out of the
// file in its checkout, as an uncommitted change. The hunk is the Hunk-th of
// Path's diff between Into and Commit (git diff Into...Commit), Path named as
// that diff names it, from the top of the repository; its body,
// its lines each with its " ", "-" or "+", is Lines: the host refuses if the
// checkout's HEAD is not Commit, or the hunk is not that any more.
type UndoHunkParams struct {
	CheckoutParams
	Path   string `json:"path"`
	Into   string `json:"into"`
	Commit string `json:"commit"`
	Hunk   int    `json:"hunk"`
	Lines  string `json:"lines"`
}

// DiffLine is one line of a diff: an added line by its number in the file as
// changed, a removed one by its number in the file before.
type DiffLine struct {
	Side DiffSide `json:"side"`
	Line int      `json:"line"`
}

// DiffSide says which file of a diff a line number counts in: the file as
// changed, or the one before, for a line the change removed.
type DiffSide string

const (
	SideNew DiffSide = "new"
	SideOld DiffSide = "old"
)

// LineRange is lines Line to EndLine of Path, on one side of a diff. Lines is
// their text when the comment was written, so a client can tell that they
// have changed since.
type LineRange struct {
	Path    string   `json:"path"`
	Side    DiffSide `json:"side"`
	Line    int      `json:"line"`
	EndLine int      `json:"endLine"`
	Lines   []string `json:"lines"`
}

// ReviewComment is a comment on lines of a checkout's diff, kept by the host
// until it is deleted. A draft has no SentAt; a sent one names the session it
// went to and when (RFC 3339), and Resolved once the user says it was dealt
// with.
type ReviewComment struct {
	ID string `json:"id"`
	LineRange
	Body     string `json:"body"`
	SentTo   string `json:"sentTo,omitempty"`
	SentAt   string `json:"sentAt,omitempty"`
	Resolved bool   `json:"resolved,omitempty"`
}

// ReviewCommentList is a checkout's draft comments, oldest first.
type ReviewCommentList struct {
	Comments []ReviewComment `json:"comments"`
}

// AddCommentParams adds a draft comment to a checkout.
type AddCommentParams struct {
	CheckoutParams
	LineRange
	Body string `json:"body"`
}

// EditCommentParams changes the text of a draft comment.
type EditCommentParams struct {
	CheckoutParams
	ID   string `json:"id"`
	Body string `json:"body"`
}

// MarkSentParams marks drafts as sent to the session named To, now. An id
// gone, or a comment already sent, is left as it is.
type MarkSentParams struct {
	CheckoutParams
	IDs []string `json:"ids"`
	To  string   `json:"to"`
}

// ResolveCommentsParams marks sent comments resolved, or open again. A draft
// or an id gone is left as it is.
type ResolveCommentsParams struct {
	CheckoutParams
	IDs      []string `json:"ids"`
	Resolved bool     `json:"resolved"`
}

// DeleteCommentsParams deletes comments, drafts or sent. An id already gone is ignored.
type DeleteCommentsParams struct {
	CheckoutParams
	IDs []string `json:"ids"`
}

// PathsParams stages, unstages or reverts paths.
type PathsParams struct {
	CheckoutParams
	Paths []string `json:"paths"`
}

// PushParams pushes the checkout's branch. Confirm repeats the detail of the
// conflict a push was refused with, to push all the same.
//
// Lease, the full id the push plan gave, replaces the remote branch only if it
// is still at that commit (git push --force-with-lease); there is no plain
// force. NoUpstream leaves a branch's first push without setting its upstream.
type PushParams struct {
	CheckoutParams
	Confirm    string `json:"confirm,omitempty"`
	Lease      string `json:"lease,omitempty"`
	NoUpstream bool   `json:"noUpstream,omitempty"`
}

// PushPlan is what a push of the checked-out branch would do, as of the last
// fetch. It goes to Target on Remote; NewBranch is a branch with no upstream
// yet, whose push sets one. Commits are what it sends, newest first, and
// Replaced the commits on the remote branch that the branch no longer has,
// as after an amend or a rebase: a push then replaces the remote branch, with
// Lease the commit it must still be at. More and MoreReplaced say there are
// more than MaxPushPlanCommits of each.
type PushPlan struct {
	Branch       string       `json:"branch"`
	Remote       string       `json:"remote"`
	Target       string       `json:"target"`
	NewBranch    bool         `json:"newBranch,omitempty"`
	Commits      []CommitInfo `json:"commits"`
	More         bool         `json:"more,omitempty"`
	Replaced     []CommitInfo `json:"replaced"`
	MoreReplaced bool         `json:"moreReplaced,omitempty"`
	Lease        string       `json:"lease,omitempty"`
}

// MaxPushPlanCommits is the most commits of each kind a push plan lists.
const MaxPushPlanCommits = 50

// CommitParams commits Paths. ExpectedHead is the HEAD that was shown; a moved
// head is a conflict.
type CommitParams struct {
	PathsParams
	Message      string `json:"message"`
	ExpectedHead string `json:"expectedHead,omitempty"`
	// Amend replaces the last commit, which must be ExpectedHead, with one
	// that has the message and also the paths, which may be none.
	Amend bool `json:"amend,omitempty"`
	// Staged commits what is staged of each path, leaving its unstaged
	// changes in the working tree; a path with nothing staged goes whole.
	// Without it each path goes as it is in the working tree. Since minor 11.
	Staged bool `json:"staged,omitempty"`
}

// LastCommit is the commit an amend would replace. Pushed names the
// remote-tracking branches that already have it, at most MaxPushedBranches;
// an amend makes a new commit, which a push to them refuses.
type LastCommit struct {
	CommitInfo
	Message string   `json:"message"`
	Pushed  []string `json:"pushed"`
}

// MaxPushedBranches is the most remote branches LastCommit names.
const MaxPushedBranches = 5

// CommitResult is the new commit.
type CommitResult struct {
	Commit string `json:"commit"`
}

// PullMode is how a pull brings in commits when the branch has moved on too.
type PullMode string

const (
	PullMerge  PullMode = "merge"
	PullRebase PullMode = "rebase"
)

// PullParams pulls the checkout's branch. With no Mode it uses the project's
// PullMode; with neither it only fast-forwards, and a branch that has moved
// on as well is refused with a conflict whose Detail is "diverged", to be
// asked again with a Mode.
type PullParams struct {
	CheckoutParams
	Mode PullMode `json:"mode,omitempty"`
}

// PullResult is what git said, or the conflicts a merge or rebase stopped
// with, left under way.
type PullResult struct {
	Output    string         `json:"output"`
	Conflicts []ConflictFile `json:"conflicts,omitempty"`
}

// GitOutput is what git printed for a fetch, pull or push.
type GitOutput struct {
	Output string `json:"output"`
}

// BranchList is a project's local branches.
type BranchList struct {
	Current  string   `json:"current"`
	Branches []string `json:"branches"`
}

// SessionExited is the data of session.exited.
type SessionExited struct {
	ID       string `json:"id"`
	ExitCode int    `json:"exitCode"`
	Ended    bool   `json:"ended,omitempty"` // somebody ended it; no failure
}

// FilesChanged is the data of files.changed.
type FilesChanged struct {
	CheckoutParams
	Paths []string `json:"paths"`
}

// HostNotice is the data of host.notice.
type HostNotice struct {
	Kind    NoticeKind `json:"kind"`
	Message string     `json:"message"`
}

// The message of an offline notice. An empty one says it is over.
const (
	RelayUnreachable = "unreachable"
	RelayRefused     = "refused"
)

// StateNotice is a state file the host could not read and moved aside: where
// it is kept, and what was lost with it.
type StateNotice struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// StateNoticeList is the result of state.notices.
type StateNoticeList struct {
	Notices []StateNotice `json:"notices"`
}

// StateNoticeParams names a file moved aside, by its path.
type StateNoticeParams struct {
	Path string `json:"path"`
}

// NoticeKind is what a host notice is about.
type NoticeKind string

// Host notices.
const (
	NoticeOffline     NoticeKind = "offline"
	NoticeUpdateReady NoticeKind = "updateReady"
	// NoticeDiskFull says the disk holding the host's state refuses writes,
	// and which: an empty message says it takes them again.
	NoticeDiskFull NoticeKind = "diskFull"
)

// DeviceList is the result of devices.list. Self is the caller's device id, or
// "shell" on this computer.
type DeviceList struct {
	Devices []Device       `json:"devices"`
	Self    string         `json:"self"`
	Notices []DeviceNotice `json:"notices"`
	// EmailPairing is whether this machine takes devices paired by email.
	EmailPairing bool `json:"emailPairing"`
}

// EmailPairingParams turns pairing by email on or off. On is taken only from
// this computer; off from it or an Owner device.
type EmailPairingParams struct {
	On bool `json:"on"`
}

// RevokeResult is what devices.revoke did. Others were added, verified or
// raised since the revoked device was first seen and are still listed.
type RevokeResult struct {
	Removed  []Device `json:"removed"`
	Others   []Device `json:"others,omitempty"`
	Warning  string   `json:"warning"`
	NotSaved bool     `json:"notSaved,omitempty"` // they would return at a restart
}

// AuditParams picks audit entries. Empty fields match anything.
type AuditParams struct {
	Action   string `json:"action,omitempty"`
	DeviceID string `json:"deviceId,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

// AuditList is the newest matching entries, newest first.
type AuditList struct {
	Entries []AuditEntry `json:"entries"`
}

// GrantChallengeParams asks to re-confirm one grant: the method, the device it
// is about (empty for a link) and the role it gives (empty for a link).
type GrantChallengeParams struct {
	Method string `json:"method"`
	ID     string `json:"id,omitempty"`
	Role   Role   `json:"role,omitempty"`
}

// GrantChallenge is good once, on this connection, for two minutes.
type GrantChallenge struct {
	Nonce     string `json:"nonce"`
	PasskeyID string `json:"passkeyId"` // the passkey this device enrolled
}

// GrantProof is a device's re-confirmation: the passkey's assertion over
// SHA-384 of the grant message, and both identity signatures of the message.
// All fields are base64url without padding. A local connection sends none.
type GrantProof struct {
	Nonce             string `json:"nonce"`
	AuthenticatorData string `json:"authenticatorData"`
	ClientDataJSON    string `json:"clientDataJSON"`
	Signature         string `json:"signature"`
	MLDSASignature    string `json:"mldsaSignature"`
	Ed25519Signature  string `json:"ed25519Signature"`
}

// StartPairingParams makes a pairing link.
type StartPairingParams struct {
	Grant *GrantProof `json:"grant,omitempty"`
}

// PairingLink is a secret: it is shown once and kept nowhere.
type PairingLink struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expiresAt"`
	// QR is the link as a QR code, one row per string, '1' for a dark square,
	// with no quiet zone. Empty if the link was too long for one.
	QR []string `json:"qr,omitempty"`
}

// VerifyParams answers for the pending device with this fingerprint. With Yes
// false it is removed, which needs no proof.
type VerifyParams struct {
	Fingerprint string      `json:"fingerprint"`
	Yes         bool        `json:"yes"`
	Grant       *GrantProof `json:"grant,omitempty"`
}

// ConfirmParams confirms a device paired by email at the computer.
// Fingerprint is the device's, as listed with the safety code the person
// compared.
type ConfirmParams struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
}

// SetRoleParams changes a role. Only a raise needs proof.
type SetRoleParams struct {
	ID    string      `json:"id"`
	Role  Role        `json:"role"`
	Grant *GrantProof `json:"grant,omitempty"`
	// Fingerprint is the device's, as listed with the safety code the person
	// compared. Making a device paired by email an Owner needs it.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// DeviceKeys are a device's public keys, base64url, from which a client works
// out the safety code and fingerprint itself.
type DeviceKeys struct {
	MLDSA   string `json:"mldsa"`
	Ed25519 string `json:"ed25519"`
}

// UsageWindow is how much of one of the sign-in's limits is used. Name is
// Claude Code's: "five_hour" or "seven_day". ResetsAt is Unix seconds, 0 when
// not said.
type UsageWindow struct {
	Name     string `json:"name"`
	Percent  int    `json:"percent"`
	ResetsAt int64  `json:"resetsAt,omitempty"`
}

// SessionUsage is what one session's status line last reported. CostUSD is
// Claude Code's own estimate.
type SessionUsage struct {
	ID             string  `json:"id"`
	ContextPercent *int    `json:"contextPercent,omitempty"`
	CostUSD        float64 `json:"costUsd,omitempty"`
	// Model is what the session runs on now, as its status line names it,
	// which /model may have changed since the launch.
	Model string `json:"model,omitempty"`
}

// Usage answers usage.get and travels with usage.changed. Windows is empty for
// an API key sign-in, which has no limits.
type Usage struct {
	StatusLine bool           `json:"statusLine"`
	Windows    []UsageWindow  `json:"windows"`
	Sessions   []SessionUsage `json:"sessions"`
}

// UsageSetParams turns reading the status line on or off.
type UsageSetParams struct {
	On bool `json:"on"`
}

// Worktree is one working tree of a project's repository. Dirty counts files
// with uncommitted or untracked changes. Kept says why it cannot be removed,
// and is empty when it can.
type Worktree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	// Repo is the repository it belongs to, as the request for the list named
	// it: empty for the project folder's own.
	Repo     string `json:"repo,omitempty"`
	Main     bool   `json:"main,omitempty"`
	Dirty    int    `json:"dirty,omitempty"`
	Merged   bool   `json:"merged,omitempty"`
	Prunable bool   `json:"prunable,omitempty"`
	Kept     string `json:"kept,omitempty"`
	// Made says Flockdeck made the tree, for a session or from Worktrees:
	// only such a tree's work can be discarded with its branch.
	Made bool `json:"made,omitempty"`
	// Behind and Ahead count the commits of the project folder's HEAD that
	// this tree's HEAD lacks, and its own that the project folder's lacks.
	Behind int `json:"behind,omitempty"`
	Ahead  int `json:"ahead,omitempty"`
}

// IgnoredFiles is what removing a working tree deletes that git does not
// keep: its ignored files, how many and their size in bytes, and the first
// of git's names for them, a fully ignored folder as one name ending in "/".
// More is true when the count stopped at proto.MaxIgnoredWalk.
type IgnoredFiles struct {
	Count int      `json:"count"`
	Bytes int64    `json:"bytes"`
	Paths []string `json:"paths"`
	More  bool     `json:"more,omitempty"`
}

// Overlap is two working trees whose work touches the same files. Conflicts are
// those of Files git could not merge.
type Overlap struct {
	A         string   `json:"a"`
	B         string   `json:"b"`
	Files     []string `json:"files"`
	Conflicts []string `json:"conflicts,omitempty"`
}

// WorktreeList answers vcs.worktrees.list.
type WorktreeList struct {
	Worktrees []Worktree `json:"worktrees"`
	Overlaps  []Overlap  `json:"overlaps"`
	// Order is the merge order: one entry per unmerged branch compared.
	Order []MergeOrder `json:"order"`
}

// MergeOrder is how one worktree's branch stands for merging into the
// project folder's commit: Clean when it merges without a conflict now, and
// Breaks, the other worktrees that merge cleanly now but would conflict
// once this one has landed, each with the files it would conflict in.
type MergeOrder struct {
	Path   string      `json:"path"`
	Clean  bool        `json:"clean"`
	Breaks []MergeHurt `json:"breaks,omitempty"`
}

// MergeHurt is a worktree a merge would make conflict, and in which files.
type MergeHurt struct {
	Path  string   `json:"path"`
	Files []string `json:"files"`
}

// WorktreeCreateParams makes a working tree on a new branch.
type WorktreeCreateParams struct {
	RepoParams
	Branch string `json:"branch"`
}

// WorktreeRemoveParams removes a working tree that is clean and merged.
type WorktreeRemoveParams struct {
	RepoParams
	Path string `json:"path"`
	// DeleteBranch deletes the tree's branch too, once the folder is
	// removed, and only as merged.
	DeleteBranch bool `json:"deleteBranch,omitempty"`
	// Discard removes a tree Flockdeck made whose work is not merged or not
	// committed, and deletes its branch whatever it holds: a session's work
	// thrown away. The last commit, of the branch or of a tree on none, is
	// written to the audit log, so it can be found again. A tree made by
	// hand, one a session runs in, or one kept for any other reason, stays.
	Discard bool `json:"discard,omitempty"`
}

// PruneResult is how many records of missing folders were dropped.
type PruneResult struct {
	Pruned int `json:"pruned"`
}

// Key describes a stored API key. Its value is in no message from the host.
type Key struct {
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
	Masked    string `json:"masked"`
}

// KeyList answers the keys methods.
type KeyList struct {
	Keys []Key `json:"keys"`
}

// KeyParams names a key.
type KeyParams struct {
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
}

// KeySetParams adds or replaces a key.
type KeySetParams struct {
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
	Value     string `json:"value"`
}

// ProviderKind is what serves a provider's model.
type ProviderKind string

// Provider kinds. Anthropic is the built-in default, which runs Claude Code
// as it is set up on the machine. MLXASM, from minor 22, is an mlx-asm the
// user built, run by the host on a model file the user gives, on a Mac.
const (
	ProviderAnthropic ProviderKind = "anthropic"
	ProviderCustom    ProviderKind = "custom"
	ProviderOllama    ProviderKind = "ollama"
	ProviderMLXASM    ProviderKind = "mlxasm"
)

// EnvPair is one variable a provider adds to Claude Code's environment.
type EnvPair struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// The variables that say where a provider's requests go and how they sign
// in. The host sets ProviderBaseURLEnv and ProviderTokenEnv to the
// provider's address and token, and starts a session on a provider other
// than Anthropic without ProviderAccountEnv, Claude Code's ways of signing in
// to Anthropic. A provider's own variables may name none of them
// (ProviderReservedEnv), so they cannot send its token to another server.
const (
	ProviderBaseURLEnv = "ANTHROPIC_BASE_URL"
	ProviderTokenEnv   = "ANTHROPIC_AUTH_TOKEN"
)

var (
	ProviderAccountEnv = []string{
		"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_CUSTOM_HEADERS",
		"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "ANTHROPIC_BEDROCK_BASE_URL", "ANTHROPIC_VERTEX_BASE_URL",
	}
	ProviderReservedEnv = append([]string{ProviderBaseURLEnv, ProviderTokenEnv}, ProviderAccountEnv...)
	// ProviderExtraEnv may be set by a provider beside Claude Code's own
	// ANTHROPIC_ and CLAUDE_CODE_ variables.
	ProviderExtraEnv = []string{"MAX_THINKING_TOKENS", "API_TIMEOUT_MS", "DISABLE_TELEMETRY"}
)

// Provider is a server Claude Code can be started against. Its token is in no
// message from the host: HasToken says whether one is kept.
type Provider struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Kind      ProviderKind `json:"kind"`
	BaseURL   string       `json:"baseUrl,omitempty"`
	Model     string       `json:"model,omitempty"`
	ModelsURL string       `json:"modelsUrl,omitempty"`
	Env       []EnvPair    `json:"env,omitempty"`
	HasToken  bool         `json:"hasToken,omitempty"`
	// The settings of a server the host runs: ContextLength, IdleTimeout
	// and Port for kinds ollama and mlxasm, KVCacheType and Parallel for
	// ollama only.
	ContextLength int    `json:"contextLength,omitempty"`
	KVCacheType   string `json:"kvCacheType,omitempty"`
	Parallel      int    `json:"parallel,omitempty"`
	IdleTimeout   string `json:"idleTimeout,omitempty"` // a Go duration, such as 10m
	Port          int    `json:"port,omitempty"`
	// The mlx-asm server's settings, for kind mlxasm only, from minor 22.
	// Program is the path of the mlx-asm program in its checkout, or empty
	// to find it on PATH; ModelPath and DraftPath are GGUF files on the
	// machine. Q4 runs the model with 4-bit weights.
	Program    string `json:"program,omitempty"`
	ModelPath  string `json:"modelPath,omitempty"`
	DraftPath  string `json:"draftPath,omitempty"`
	DraftCount int    `json:"draftCount,omitempty"`
	Q4         bool   `json:"q4,omitempty"`
}

// ProviderPreset is a kind of provider the user can add, with what the form
// starts with.
type ProviderPreset struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Provider Provider `json:"provider"`
	// Unavailable, from minor 22, is why this kind cannot run on the
	// machine; it is offered all the same, with the reason.
	Unavailable string `json:"unavailable,omitempty"`
}

// ProviderList answers the providers methods. The built-in Anthropic provider
// is first.
type ProviderList struct {
	Providers []Provider       `json:"providers"`
	Presets   []ProviderPreset `json:"presets"`
}

// ProviderSetParams adds a provider, when Provider.ID is empty, or changes
// one. An empty Token keeps the one kept; ClearToken removes it.
type ProviderSetParams struct {
	Provider   Provider `json:"provider"`
	Token      string   `json:"token,omitempty"`
	ClearToken bool     `json:"clearToken,omitempty"`
}

// ProviderModels answers providers.models: the model ids the provider's
// server lists.
type ProviderModels struct {
	Models []string `json:"models"`
}

// ProviderState is where the server Flockdeck runs for a provider is.
type ProviderState string

// Provider states. Only a provider whose server Flockdeck runs has one.
const (
	ProviderStopped     ProviderState = "stopped"
	ProviderStarting    ProviderState = "starting"
	ProviderDownloading ProviderState = "downloading"
	ProviderLoading     ProviderState = "loading"
	ProviderReady       ProviderState = "ready"
	ProviderRefused     ProviderState = "refused"
)

// SessionMoveParams starts a session again on another provider, resuming
// its conversation: on a local one when Anthropic has run out, and back on
// Anthropic once the limit resets.
type SessionMoveParams struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	// StartAnyway is SessionStartParams.StartAnyway, for a move that a
	// computer short of memory refused with CodeLowMemory. A host before it
	// does not check memory on a move, so a client sends it without asking
	// the host's minor.
	StartAnyway bool `json:"startAnyway,omitempty"`
	// AfterTurn moves a session that is working, or asking the user, once
	// its turn ends, rather than cutting the turn short; one between turns
	// moves at once. From minor 24: a host before it moves at once.
	AfterTurn bool `json:"afterTurn,omitempty"`
}

// ProviderCode says which refusal a refused provider's status is, for the
// ones a window offers a next step for: download the model, install Ollama.
type ProviderCode string

// Provider refusal codes. A refusal without one has no next step but its
// reason.
const (
	ProviderNotInstalled ProviderCode = "not_installed"
	ProviderModelMissing ProviderCode = "model_missing"
	ProviderNoGPUFit     ProviderCode = "no_gpu_fit"
	ProviderLowMemory    ProviderCode = "low_memory"
	ProviderPullFailed   ProviderCode = "pull_failed"
)

// ProviderStatus answers providers.status and travels with
// provider.status. State is empty for a provider whose server Flockdeck does
// not run. VRAM is the GPU memory the loaded model uses, while ready; Reason
// is why it was refused and Code which refusal it is; Warning is something to know that did not stop it.
// Completed and Total are the bytes of the download step, while downloading.
type ProviderStatus struct {
	ID        string        `json:"id"`
	State     ProviderState `json:"state,omitempty"`
	VRAM      int64         `json:"vram,omitempty"`
	Reason    string        `json:"reason,omitempty"`
	Code      ProviderCode  `json:"code,omitempty"`
	Warning   string        `json:"warning,omitempty"`
	Completed int64         `json:"completed,omitempty"`
	Total     int64         `json:"total,omitempty"`
}

// OwnersOnly keeps providers.changed to Owner connections, as the
// providers methods are.
func (ProviderList) OwnersOnly() bool { return true }

// OwnersOnly keeps provider.status to Owner connections, as the providers
// methods are.
func (ProviderStatus) OwnersOnly() bool { return true }

// ProviderParams sets a project's default provider; empty is Anthropic.
type ProviderParams struct {
	ProjectID string `json:"projectId"`
	Provider  string `json:"provider"`
}

// ClaudeStatus is the installed Claude Code. SignedIn is absent when it did not
// say. APIKey says a key Claude Code signs in with is set: in the host's
// environment, by apiKeyHelper in Claude's settings, or saved for the project
// asked about. A key is never tried, so it counts whether it works or not.
type ClaudeStatus struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	SignedIn  *bool  `json:"signedIn,omitempty"`
	APIKey    bool   `json:"apiKey,omitempty"`
	// Provider is the name of the provider the project's sessions start on,
	// when it is not Anthropic: they need no Anthropic sign-in.
	Provider string `json:"provider,omitempty"`
	// Needs is the oldest Claude Code Flockdeck runs, set only when the
	// installed one is older: sessions are refused until it is updated.
	Needs string `json:"needs,omitempty"`
}

// ClaudeStatusParams names the project a status is for, whose saved keys
// count, or none.
type ClaudeStatusParams struct {
	ProjectID string `json:"projectId,omitempty"`
}

// ModelParams sets a project's default model; empty means Claude's own.
type ModelParams struct {
	ProjectID string `json:"projectId"`
	Model     string `json:"model"`
}

// Helper is a session another one started. Finished means it has an answer
// stored; ReadByParent that its parent has been given it.
type Helper struct {
	SessionID    string       `json:"sessionId"`
	ParentID     string       `json:"parentId"`
	Name         string       `json:"name"`
	State        SessionState `json:"state"`
	Finished     bool         `json:"finished"`
	ReadByParent bool         `json:"readByParent"`
	// Worktrees are the worktrees of a helper in a worktree set, one per
	// repository, each reviewed and merged on its own.
	Worktrees []string `json:"worktrees,omitempty"`
	// Checkout is the worktree of a helper that has one of its own, or the
	// folder of its worktree set, and Branch its branch, kept after its
	// session ends: a helper that stopped without an answer leaves its work
	// there. A helper in its parent's folder has neither. From minor 25.
	Checkout string `json:"checkout,omitempty"`
	Branch   string `json:"branch,omitempty"`
}

// SpawnRequest is a helper a session wants to start and the user has not
// answered about.
type SpawnRequest struct {
	ID        string `json:"id"`
	ParentID  string `json:"parentId"`
	Parent    string `json:"parent"` // its name
	ProjectID string `json:"projectId"`
	Task      string `json:"task"`
	Worktree  string `json:"worktree,omitempty"` // new branch
	// Repos is the repositories the worktree is of, in a project folder of
	// several: one, or for a worktree set, each of them.
	Repos    []string `json:"repos,omitempty"`
	Model    string   `json:"model,omitempty"`
	Provider string   `json:"provider,omitempty"` // the provider's name
	Role     string   `json:"role"`
	Mode     string   `json:"mode,omitempty"` // permission mode; empty is the user's setting
}

// TeamState answers team.tree and travels with team.changed.
type TeamState struct {
	Helpers []Helper       `json:"helpers"`
	Pending []SpawnRequest `json:"pending"`
	// PerSession is how many helpers of one session may run at once, and
	// OnComputer how many helpers in all. From minor 14; an older host has
	// neither.
	PerSession int `json:"perSession,omitempty"`
	OnComputer int `json:"onComputer,omitempty"`
}

// ResultList answers team.results.
type ResultList struct {
	Results []Result `json:"results"`
}

// ApproveSpawnParams answers a SpawnRequest.
type ApproveSpawnParams struct {
	ID    string `json:"id"`
	Allow bool   `json:"allow"`
}

// PullModeParams sets a project's PullMode, or with none forgets it.
type PullModeParams struct {
	ProjectID string   `json:"projectId"`
	Mode      PullMode `json:"mode,omitempty"`
}

// FormatOnSaveParams sets a project's FormatOnSave.
type FormatOnSaveParams struct {
	ProjectID string `json:"projectId"`
	On        bool   `json:"on"`
}

// RerunOnSaveParams sets a project's RerunOnSave.
type RerunOnSaveParams struct {
	ProjectID string `json:"projectId"`
	On        bool   `json:"on"`
}

// SpawnAskParams sets whether a project's spawns ask the user.
type SpawnAskParams struct {
	ProjectID string `json:"projectId"`
	Ask       bool   `json:"ask"`
}

// CheckDef is one command a project's checks file lists.
type CheckDef struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}

// ChecksState answers checks.get. Runs holds the latest run of each check on
// Commit, and nothing of any other commit. Hash names the file's content, and
// checks.allow takes it back.
type ChecksState struct {
	Present bool       `json:"present"`
	Problem string     `json:"problem,omitempty"` // why the file cannot be used
	Hash    string     `json:"hash,omitempty"`
	Allowed bool       `json:"allowed"`
	Commit  string     `json:"commit"`
	Dirty   bool       `json:"dirty"`
	Checks  []CheckDef `json:"checks"`
	Runs    []CheckRun `json:"runs"`
}

// CheckAllowParams lets the checks file with this hash run.
type CheckAllowParams struct {
	CheckoutParams
	Hash string `json:"hash"`
}

// CheckOutputParams names the log of a run.
type CheckOutputParams struct {
	ProjectID string `json:"projectId"`
	LogFile   string `json:"logFile"`
}

// CheckOutput is the end of a run's log.
type CheckOutput struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

// ConflictFile is a file with an unresolved merge. Ours or Theirs is false when
// that side deleted it.
type ConflictFile struct {
	Path   string `json:"path"`
	Ours   bool   `json:"ours"`
	Theirs bool   `json:"theirs"`
	// Submodule is set for a submodule moved to different commits, which
	// has no text to merge: a side is taken whole.
	Submodule bool `json:"submodule,omitempty"`
}

// ConflictList answers vcs.conflicts.
type ConflictList struct {
	Files []ConflictFile `json:"files"`
}

// ResolveParams marks a path resolved. Take is empty to stage the file as it
// is, "ours", "theirs" or "delete".
type ResolveParams struct {
	CheckoutParams
	Path string `json:"path"`
	Take string `json:"take,omitempty"`
}

// RoleList answers the team.roles methods.
type RoleList struct {
	Roles []AgentRole `json:"roles"`
}

// BranchSummary is what a checkout's branch holds that the project's own
// checkout does not: its newest commits, newest first, and the files it
// changed, with the lines added and removed. Total counts all its commits;
// FilesCut is set when there were more than MaxSummaryFiles files.
type BranchSummary struct {
	Branch     string       `json:"branch"`
	Commit     string       `json:"commit"`
	Into       string       `json:"into"`
	IntoCommit string       `json:"intoCommit"`
	Total      int          `json:"total"`
	Commits    []CommitInfo `json:"commits"`
	Files      []FileStat   `json:"files"`
	FilesCut   bool         `json:"filesCut,omitempty"`
}

// FileStat is the lines a change added to and removed from a file. A binary
// file has neither.
type FileStat struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary,omitempty"`
}

// The most of a branch summary.
const (
	MaxSummaryCommits = 20
	MaxSummaryFiles   = 200
)

// MergePreviewParams asks for a merge preview. Summary leaves the diffs out:
// their lists come back empty, which is all a card of counts needs.
type MergePreviewParams struct {
	CheckoutParams
	Summary bool `json:"summary,omitempty"`
	// IgnoreSpace leaves changes of whitespace alone out of the diffs, and
	// the files changed only in whitespace out of their lists. Their hunks
	// are then not the branch's, so a client offers no undo on them.
	IgnoreSpace bool `json:"ignoreSpace,omitempty"`
}

// MergeState answers vcs.mergePreview: what merging a checkout's branch into
// the project's own checkout would take, and why it may not yet be done.
type MergeState struct {
	Branch     string `json:"branch"`
	Commit     string `json:"commit"`
	Subject    string `json:"subject"`
	Into       string `json:"into"`
	IntoCommit string `json:"intoCommit"`
	Commits    int    `json:"commits"`
	Files      int    `json:"files"`
	Added      int    `json:"added"`
	Removed    int    `json:"removed"`
	Passed     int    `json:"passed"` // checks passed on Commit
	Blocked    string `json:"blocked,omitempty"`
	// Diff is the patch of the branch's committed work against Into, for the
	// files of DiffFiles whose hunks fit: every file is listed, with its
	// counts, and Cut on those left out. DiffCut says the list stopped at
	// MaxReviewFiles.
	Diff      string       `json:"diff"`
	DiffFiles []ReviewFile `json:"diffFiles"`
	DiffCut   bool         `json:"diffCut,omitempty"`
	// Uncommitted is the same for the checkout's work not committed yet: its
	// tracked files against HEAD.
	Uncommitted      string       `json:"uncommitted"`
	UncommittedFiles []ReviewFile `json:"uncommittedFiles"`
	UncommittedCut   bool         `json:"uncommittedCut,omitempty"`
	// UncommittedHidden says why the uncommitted work is left out, when the
	// checkout's config would run a program on a read of its files.
	UncommittedHidden string `json:"uncommittedHidden,omitempty"`
	// Conflicts are the files git cannot merge, found before merging.
	Conflicts []string `json:"conflicts,omitempty"`
	// Regions are where in those files the merge conflicts, as far as git
	// wrote conflict markers: at most MaxConflictRegions of them.
	Regions []ConflictRegion `json:"regions,omitempty"`
	// FastForward says Into has not moved since the branch started, so the
	// branch can go in without a merge commit.
	FastForward bool `json:"fastForward,omitempty"`
}

// ReviewFile is one file of a diff the review shows: its name as the diff
// names it, from the top of the repository, and the name it had (From) when
// renamed; Rel, its name from the checkout, or "" when it is outside it; its
// lines added and removed, none for a Binary file; Cut when its hunks are
// not in the diff, which stops at a size; and Generated for a file a program
// writes, such as a lockfile, whose hunks are left out so they do not use up
// that size.
type ReviewFile struct {
	Path      string `json:"path"`
	From      string `json:"from,omitempty"`
	Rel       string `json:"rel"`
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	Binary    bool   `json:"binary,omitempty"`
	Cut       bool   `json:"cut,omitempty"`
	Generated bool   `json:"generated,omitempty"`
}

// MaxReviewFiles is the most files a review diff lists.
const MaxReviewFiles = 1000

// MaxSetRepos is the most repositories a worktree set is made in.
const MaxSetRepos = 8

// MaxConflictRegions is the most regions a merge preview gives.
const MaxConflictRegions = 50

// ConflictRegion is one place a merge conflicts: the file, the line of the
// file on the branch merged into where it starts, and what that branch
// (Ours) and the branch merged (Theirs) have there, cut at 2000 bytes.
type ConflictRegion struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Ours   string `json:"ours"`
	Theirs string `json:"theirs"`
}

// MergeParams merges the commit the user was shown into the one shown.
type MergeParams struct {
	CheckoutParams
	Commit     string `json:"commit"`
	IntoCommit string `json:"intoCommit"`
	// FastForward moves Into to Commit without a merge commit, which only a
	// preview with FastForward allows.
	FastForward bool `json:"fastForward,omitempty"`
}

// MergeResult is the merge commit, or the files left to resolve.
type MergeResult struct {
	Commit    string         `json:"commit,omitempty"`
	Conflicts []ConflictFile `json:"conflicts,omitempty"`
}

// RefList answers vcs.refs: the checkout's branch, the local branches, most
// recently used first, and the remote-tracking branches by name.
type RefList struct {
	Current string        `json:"current"` // empty when detached
	Local   []LocalBranch `json:"local"`
	Remote  []string      `json:"remote"`
	// Tags are the newest MaxTags tags first; MoreTags says there are more.
	Tags     []Tag `json:"tags"`
	MoreTags bool  `json:"moreTags,omitempty"`
}

// Tag is a local tag and the commit it names. An annotated tag has Subject,
// the first line of its message.
type Tag struct {
	Name      string `json:"name"`
	Commit    string `json:"commit"`
	Annotated bool   `json:"annotated,omitempty"`
	Subject   string `json:"subject,omitempty"`
}

// MaxTags is the most tags RefList lists.
const MaxTags = 1000

// TagCreateParams tags Commit as Name: an annotated tag with Message when it
// has one, a lightweight one otherwise.
type TagCreateParams struct {
	CheckoutParams
	Name    string `json:"name"`
	Commit  string `json:"commit"`
	Message string `json:"message,omitempty"`
}

// TagParams names a local tag, to push.
type TagParams struct {
	CheckoutParams
	Name string `json:"name"`
}

// TagDeleteParams deletes local tag Name, and with Remote deletes it on the
// remote first.
type TagDeleteParams struct {
	CheckoutParams
	Name   string `json:"name"`
	Remote bool   `json:"remote,omitempty"`
}

// TagDeleted is what a tag delete said, and Object what the tag held: its
// commit, or an annotated tag's tag object, so that vcs.tagRestore can put it
// back exactly. Hosts before minor 19 send no Object.
type TagDeleted struct {
	GitOutput
	Object string `json:"object"`
}

// TagRestoreParams makes local tag Name again, pointing at Object as
// TagDeleted gave it.
type TagRestoreParams struct {
	CheckoutParams
	Name   string `json:"name"`
	Object string `json:"object"`
}

// LocalBranch is one local branch. Merged says HEAD holds all its commits.
// Worktree is the folder of another checkout that has it checked out.
type LocalBranch struct {
	Name     string `json:"name"`
	Upstream string `json:"upstream,omitempty"`
	Merged   bool   `json:"merged"`
	Worktree string `json:"worktree,omitempty"`
}

// SwitchParams checks out a local branch, or with Remote a remote-tracking
// branch, which makes a local branch of the same name that tracks it.
type SwitchParams struct {
	CheckoutParams
	Branch string `json:"branch"`
	Remote bool   `json:"remote,omitempty"`
}

// BranchCreateParams makes branch Name at From, a commit id or branch, or at
// HEAD when From is empty, and with Switch checks it out.
type BranchCreateParams struct {
	CheckoutParams
	Name   string `json:"name"`
	From   string `json:"from,omitempty"`
	Switch bool   `json:"switch,omitempty"`
}

// BranchRenameParams renames local branch Name to To.
type BranchRenameParams struct {
	CheckoutParams
	Name string `json:"name"`
	To   string `json:"to"`
}

// BranchDeleteParams deletes local branch Name. Without Force a branch whose
// commits are not merged is refused with a conflict.
type BranchDeleteParams struct {
	CheckoutParams
	Name  string `json:"name"`
	Force bool   `json:"force,omitempty"`
}

// BranchDeleted is the commit a deleted branch was at, in full and as git
// shortens it, so that the branch can be made again there.
type BranchDeleted struct {
	Commit string `json:"commit"`
	Short  string `json:"short"`
}

// RebaseAction is what an interactive rebase does with one commit.
type RebaseAction string

// Rebase actions. Squash and fixup fold a commit into the one before it;
// squash adds its message to that commit's, fixup drops it.
const (
	RebasePick   RebaseAction = "pick"
	RebaseReword RebaseAction = "reword"
	RebaseSquash RebaseAction = "squash"
	RebaseFixup  RebaseAction = "fixup"
	RebaseDrop   RebaseAction = "drop"
)

// RebaseStep is one commit of an interactive rebase. Message is the message
// of the commit a pick or reword makes, with whatever is squashed or fixed up
// into it; a reword needs one, and a pick with squashes and none takes the
// messages joined.
type RebaseStep struct {
	Commit  string       `json:"commit"`
	Action  RebaseAction `json:"action"`
	Message string       `json:"message,omitempty"`
}

// RebaseParams rebases the checkout's branch interactively onto Onto, a commit
// HEAD holds: Steps are every commit after Onto, each once, in their new order,
// oldest first. It is refused with a conflict when HEAD is not ExpectedHead,
// and, with Detail "rewrite", when a commit is on the branch's upstream
// already, unless Rewrite says to go ahead.
type RebaseParams struct {
	CheckoutParams
	Onto         string       `json:"onto"`
	Steps        []RebaseStep `json:"steps"`
	ExpectedHead string       `json:"expectedHead"`
	Rewrite      bool         `json:"rewrite,omitempty"`
}

// IntegrateParams merges local branch Branch into the checkout's branch, or
// with Rebase replays the checkout's commits onto it.
type IntegrateParams struct {
	CheckoutParams
	Branch string `json:"branch"`
	Rebase bool   `json:"rebase,omitempty"`
}

// OperationResult is how a git operation that can stop for conflicts ended.
// Conflicts are the files left to resolve, with the operation still under way.
type OperationResult struct {
	Conflicts []ConflictFile `json:"conflicts,omitempty"`
}

// StashList answers vcs.stashes, newest first.
type StashList struct {
	Stashes []Stash `json:"stashes"`
}

// Stash is one stash entry. ID is its commit id, which names it to the stash
// methods: its place in the list moves as stashes are made and dropped.
type Stash struct {
	ID      string `json:"id"`
	Message string `json:"message"`
	Date    string `json:"date"`
}

// StashParams stashes the checkout's changes, with Untracked its untracked
// files too.
type StashParams struct {
	CheckoutParams
	Message   string `json:"message,omitempty"`
	Untracked bool   `json:"untracked,omitempty"`
	// Paths stashes only these files, at most MaxStashPaths; none is every change.
	Paths []string `json:"paths,omitempty"`
}

// MaxStashPaths is the most files one stash names.
const MaxStashPaths = 1000

// StashBranchParams makes branch Name at the commit stash ID was made on,
// checks it out and applies the stash there, dropping it if it applies.
type StashBranchParams struct {
	CheckoutParams
	ID   string `json:"id"`
	Name string `json:"name"`
}

// StashIDParams names a stash. Keep applies it and keeps it in the list;
// otherwise it is dropped once it applies without conflicts.
type StashIDParams struct {
	CheckoutParams
	ID   string `json:"id"`
	Keep bool   `json:"keep,omitempty"`
}

// StashDropped is the stash a drop took: its commit, which git keeps until it
// prunes what nothing reaches, and its line in the list, so that
// vcs.stashRestore can put it back. Hosts before minor 19 send neither.
type StashDropped struct {
	Commit  string `json:"commit"`
	Message string `json:"message"`
}

// StashRestoreParams puts a dropped stash back on the list, as StashDropped
// gave it.
type StashRestoreParams struct {
	CheckoutParams
	Commit  string `json:"commit"`
	Message string `json:"message"`
}

// Shelf is changes put aside as a named patch, which the host keeps for the
// project's repository, outside it. ID names it to the shelf methods.
type Shelf struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Date  string   `json:"date"`
	Files []string `json:"files"`
	// Left, in vcs.shelve's answer only, is the files of the shelf that were
	// written while it was made: each holds what the shelf does not, so it
	// was left as it is, not reverted.
	Left []string `json:"left,omitempty"`
}

// ShelfList answers vcs.shelves, newest first.
type ShelfList struct {
	Shelves []Shelf `json:"shelves"`
}

// ShelveParams shelves whole files, Paths, and hunks of others, Hunks, as
// one shelf called Name, then reverts them in the working tree. A whole file
// is shelved as it differs from the last commit; a hunk as the unstaged diff
// shows it.
type ShelveParams struct {
	CheckoutParams
	Name  string      `json:"name"`
	Paths []string    `json:"paths,omitempty"`
	Hunks []ShelfHunk `json:"hunks,omitempty"`
}

// ShelfHunk is a hunk of a path's unstaged diff, as HunkParams names one.
type ShelfHunk struct {
	Path    string `json:"path"`
	Hunk    int    `json:"hunk"`
	Version string `json:"version"`
}

// ShelfIDParams names a shelf of the repository CheckoutParams names.
type ShelfIDParams struct {
	CheckoutParams
	ID string `json:"id"`
}

// UnshelveResult is how a shelf went back into the working tree. With
// Failed, the files that did not apply cleanly, the shelf is kept: a file
// with conflicts has them marked in it, and one git could not merge at all
// is left as it was.
type UnshelveResult struct {
	Files  []string `json:"files"`
	Failed []string `json:"failed,omitempty"`
}

// WhatsNew answers app.whatsNew: the release the host runs, as 1.0.14, and
// its notes as Markdown. Notes is empty when there are none, as for a
// development build.
type WhatsNew struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
}
