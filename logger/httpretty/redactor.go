package httpretty

// Redactor removes credentials from everything a Logger prints. The rules live
// in the logger package, which imports this one and registers them on init, so
// every Logger redacts without its caller having to opt in.
type Redactor struct {
	// Header reports whether values of the named header are credentials.
	Header func(name string) bool
	// Text redacts credentials in an error message or in a non-sensitive header value.
	Text func(text string) string
	// URL redacts credentials in the userinfo and query of a URL.
	URL func(rawURL string) string
	// Body redacts credentials in a complete or truncated body.
	Body func(mediatype, body string) string
	// Path reports whether bodies exchanged on a URL path are credentials.
	Path func(path string) bool
}

const redactionUnavailable = "[redacted: no redactor registered]"

// redactor hides everything until SetRedactor is called.
var redactor = Redactor{
	Header: func(string) bool { return true },
	Text:   func(string) string { return redactionUnavailable },
	URL:    func(string) string { return redactionUnavailable },
	Body:   func(string, string) string { return redactionUnavailable },
	Path:   func(string) bool { return true },
}

// SetRedactor replaces the redaction rules of every Logger. Call it from an
// init function: it is not safe to call while requests are being logged.
func SetRedactor(r Redactor) {
	redactor = r
}
