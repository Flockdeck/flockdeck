package proto

// Live templates: snippets the editor writes when Tab follows their
// abbreviation. The editor has its own; these are the person's, kept on the
// host and never read from a repository.

// Bounds of the templates kept.
const (
	MaxTemplates           = 200
	MaxTemplateAbbr        = 30
	MaxTemplateBody        = 4096
	MaxTemplateDescription = 200
)

// Template languages; an empty Language is every language.
const (
	TemplateGo         = "go"
	TemplateTypeScript = "typescript"
	TemplatePython     = "python"
)

// LiveTemplate is one template. Body is in the editor's snippet form: ${1:name}
// is a tab stop with a default, ${} where the caret ends.
type LiveTemplate struct {
	Abbr        string `json:"abbr"`
	Language    string `json:"language,omitempty"`
	Description string `json:"description,omitempty"`
	Body        string `json:"body"`
}

// LiveTemplates is every template of the person's, as one list.
type LiveTemplates struct {
	Templates []LiveTemplate `json:"templates"`
	// Unreadable is where a damaged file of templates was moved, until told.
	Unreadable string `json:"unreadable,omitempty"`
}
