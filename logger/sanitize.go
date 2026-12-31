package logger

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/flanksource/commons/collections"
)

// CommonRedactedHeaders are case-insensitive patterns for headers that carry
// credentials. Every HTTP logger and HAR capture redacts them.
var CommonRedactedHeaders = []string{
	"*Authorization*", "Bearer*", "Session*", "*SessionId*", "*Sessid*", "*Cookie", "*Token", "*-Secret", "*-Key", "*ApiKey",
	"Password", "Passwd", "Pwd",
}

// SensitivePaths are the URL paths whose bodies carry credentials under keys that
// do not identify them as such, as a Kubernetes secret's data does. HTTP loggers
// and HAR captures record these requests without their bodies.
var SensitivePaths = []*regexp.Regexp{
	regexp.MustCompile(`/api/v1/(watch/)?(namespaces/[^/]+/)?secrets(/|$)`),
	regexp.MustCompile(`/apis/[^/]+/[^/]+/(watch/)?(namespaces/[^/]+/)?connections(/|$)`),
	regexp.MustCompile(`/api/v1/namespaces/[^/]+/serviceaccounts/[^/]+/token$`),
}

// IsSensitivePath reports whether the bodies exchanged on a URL path are credentials.
func IsSensitivePath(path string) bool {
	return slices.ContainsFunc(SensitivePaths, func(pattern *regexp.Regexp) bool { return pattern.MatchString(path) })
}

// SensitiveKeys are substrings that mark a body/query key as a secret. "sessionid"
// and "sessid" cover the common session identifiers (JSESSIONID, PHPSESSID,
// ASP.NET_SessionId, x-sessionid) without redacting unrelated "session*" fields.
//
// A bare "user" is deliberately absent. It identifies a principal, it does not
// authenticate one, and as a substring it swallowed every key containing it —
// "user", "userId", "currentUser", and any object describing who a request ran
// as. Redacting those hides the half of a diagnostic that says who was acting
// while protecting nothing: the credential is named by "password", "secret",
// "token", "key", or "authorization", all of which are still matched. The
// paired-credential form "username" remains, so basic-auth style dumps are
// unchanged.
var SensitiveKeys = []string{"pass", "secret", "key", "token", "username", "password", "authorization", "sessionid", "sessid", "credential", "signature", "assertion"}

// NonSensitiveKeys names keys that must never be redacted even though they
// contain a sensitive substring. Matching is exact (case-insensitive) rather
// than by substring, so an exemption cannot silently widen: "token_type"
// exempts that key alone, not everything containing it.
//
// Extend it with MarkNonSensitive rather than assigning, so an application's
// exemptions compose with the defaults instead of replacing them.
var NonSensitiveKeys = []string{"token_type", "grant_type"}

// MarkNonSensitive exempts keys from redaction by name. Use it for a field
// whose name collides with a secret substring but whose value is not a secret
// — a "publicKey" fingerprint, a "tokenCount", an "authorizationModel" — so the
// value survives into logs and error envelopes instead of becoming "****".
//
// Call it during package init or program startup: it mutates process-global
// state and is not safe to race against concurrent logging.
func MarkNonSensitive(keys ...string) {
	for _, key := range keys {
		key = normalizeSensitiveKey(key)
		if key == "" || isNonSensitiveKey(key) {
			continue
		}
		NonSensitiveKeys = append(NonSensitiveKeys, key)
	}
}

func normalizeSensitiveKey(v string) string {
	return strings.Trim(strings.TrimSpace(strings.ToLower(v)), "_")
}

func isNonSensitiveKey(v string) bool {
	for _, k := range NonSensitiveKeys {
		if v == normalizeSensitiveKey(k) {
			return true
		}
	}
	return false
}

var inlineAuthorizationPattern = regexp.MustCompile(`(?i)\b(authorization)(\s*[:=]\s*)([A-Za-z]+)\s+([^\s,;]+)`)

var inlineKeyValuePattern = regexp.MustCompile(`([\w.-]+)["']?\s*(?:=>|[:=])\s*`)
var secretFlagPattern = regexp.MustCompile(`(?i)--(?:password|token|secret|api-key)(?:=|\s+)`)
var cookiePattern = regexp.MustCompile(`(?i)(\bcookie\s*:\s*)[^\s"';]+(?:;\s*[^\s"';]+)*`)

// IsSensitiveKey reports whether the value of a header or of a field of a body
// is a secret: IsSensitiveLogKey says so, or the key holds one of SensitiveKeys
// anywhere, as "keyword" does.
func IsSensitiveKey(v string) bool {
	v = normalizeSensitiveKey(v)
	if isNonSensitiveKey(v) {
		return false
	}
	for _, k := range SensitiveKeys {
		if v == k || strings.Contains(v, k) {
			return true
		}
	}
	return IsSensitiveLogKey(v)
}

// IsSensitiveLogKey reports whether the value of a key in text is a secret. It
// goes by the words of the key, as PGPASSWORD, NPM_AUTH or accessToken, so
// ordinary words that hold one of SensitiveKeys, such as "keyword", stay visible.
// A key that says where a secret is, such as token_file, is none, and neither is
// a public_key.
func IsSensitiveLogKey(v string) bool {
	v = strings.Trim(strings.TrimSpace(strings.ToLower(v)), " _-.'\"{}[]")
	if isNonSensitiveKey(v) {
		return false
	}
	if v == "username" || v == "pwd" {
		return true
	}
	if plainNamePattern.MatchString(v) {
		return secretName(v, false)
	}
	// Not a name but the start of a message, whose words are only taken whole.
	return slices.ContainsFunc(strings.FieldsFunc(v, func(r rune) bool { return r == '_' || r == '-' || r == '.' }), func(part string) bool {
		return part == "pwd" || slices.Contains(secretWords, part)
	})
}

func SanitizeHeaders(headers http.Header, redactedHeaders ...string) http.Header {
	var redacted = http.Header{}

	redactedHeaders = append(redactedHeaders, CommonRedactedHeaders...)

	for key, values := range headers {
		key = http.CanonicalHeaderKey(key)

		if collections.MatchItems(http.CanonicalHeaderKey(key), redactedHeaders...) {
			redacted.Add(key, PrintableSecret(strings.Join(values, ",")))
			continue
		}

		redacted[key] = values
	}

	return redacted
}

// PrintableSecret returns an approximation of a secret for debugging.
// Handles structured formats:
//   - "Basic dXNlcjpwYXNz" → "Basic dXN****c"
//   - "Bearer tok_abc123"  → "Bearer tok****3"
//   - "user:password"      → "u****:p****"
//   - plain strings        → length-based redaction
func PrintableSecret(secret string) string {
	if len(secret) == 0 {
		return ""
	}

	// "Basic <cred>" or "Bearer <token>" — redact only the credential part
	if scheme, cred, ok := strings.Cut(secret, " "); ok {
		lower := strings.ToLower(scheme)
		if lower == "basic" || lower == "bearer" || lower == "token" {
			return scheme + " " + printableValue(cred)
		}
	}

	// "user:password" — redact each half independently
	if user, pass, ok := strings.Cut(secret, ":"); ok && !strings.Contains(secret, " ") {
		return printableValue(user) + ":" + printableValue(pass)
	}

	return printableValue(secret)
}

func printableValue(s string) string {
	switch {
	case len(s) == 0:
		return ""
	case len(s) > 64:
		return fmt.Sprintf("****,length=%d", len(s))
	case len(s) > 32:
		return fmt.Sprintf("%s****%s", s[0:3], s[len(s)-1:])
	case len(s) >= 16:
		return fmt.Sprintf("%s****%s", s[0:1], s[len(s)-2:])
	case len(s) > 10:
		return fmt.Sprintf("****%s", s[len(s)-1:])
	case len(s) > 1:
		return fmt.Sprintf("%s****", s[0:1])
	default:
		return "****"
	}
}

func StripSecretsFromMap[V comparable](m map[string]V) map[string]any {
	clone := make(map[string]any)
	var zero V
	for k, v := range m {
		if v == zero {
			continue
		}
		if nestedMap, ok := any(v).(map[string]any); ok {
			clone[k] = StripSecretsFromMap(nestedMap)
		} else {
			if IsSensitiveKey(k) {
				clone[k] = PrintableSecret(fmt.Sprintf("%v", v))
			} else {
				clone[k] = v
			}
		}
	}
	return clone
}

// RedactLogMessage removes common inline secret patterns from log messages.
func RedactLogMessage(text string) string {
	return StripSecrets(text)
}

// StripSecrets takes a URL, YAML, INI, or log-formatted text and removes any potentially secret data:
// the values of keys that IsSensitiveLogKey names, cookies, the passwords of URLs, private keys, and
// the tokens of well-known services. Use StripSecretsFromCommand for a command line.
// Short redacted values keep a tiny prefix/suffix to aid troubleshooting; long values only keep length.
//
// extraKeys adds application-specific key names (case-insensitive substring
// match) on top of the built-in heuristics, so a caller that knows "session_id"
// is sensitive gets it redacted here too.
func StripSecrets(text string, extraKeys ...string) string {
	if text == "" {
		return ""
	}
	if uri, ok := parseAbsoluteURL(text); ok {
		uri.RawQuery = redactQuery(uri.RawQuery, func(key string) bool { return matchesSensitiveKey(key, extraKeys) })
		return stripSecretShapes(uri.Redacted())
	}
	text = stripDigest(stripURLPasswords(stripSecretShapes(text), false))
	text = cookiePattern.ReplaceAllString(text, "${1}"+maskedSecret)
	text = redactValues(text, secretFlagPattern, nil)

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if redacted, ok := redactSensitiveLine(line, extraKeys); ok {
			lines[i] = redacted
			continue
		}
		lines[i] = redactInlineSecrets(line, extraKeys)
	}
	return stripLabels(stripBearer(strings.Join(lines, "\n"), redactSecretLiteral), redactSecretLiteral)
}

// matchesSensitiveKey reports whether key is sensitive, either by the built-in
// IsSensitiveLogKey heuristics or by a case-insensitive substring match against
// any of extraKeys.
func matchesSensitiveKey(key string, extraKeys []string) bool {
	if IsSensitiveLogKey(key) {
		return true
	}
	normalized := normalizeSensitiveKey(key)
	if normalized == "" || isNonSensitiveKey(normalized) {
		return false
	}
	folded := foldSensitiveKey(normalized)
	for _, extra := range extraKeys {
		extra = foldSensitiveKey(normalizeSensitiveKey(extra))
		if extra != "" && strings.Contains(folded, extra) {
			return true
		}
	}
	return false
}

// foldSensitiveKey drops the separators that distinguish the spellings of one
// key, so an extraKey of "session_id" also matches the header "Session-ID" and
// the field "session.id".
func foldSensitiveKey(key string) string {
	return strings.NewReplacer("_", "", "-", "", ".", "").Replace(key)
}

func parseAbsoluteURL(text string) (*url.URL, bool) {
	uri, err := url.Parse(text)
	return uri, err == nil && uri.Scheme != "" && uri.Host != ""
}

func redactSensitiveLine(line string, extraKeys []string) (string, bool) {
	idx := strings.IndexAny(line, ":=")
	if idx <= 0 {
		return "", false
	}
	key := strings.Trim(line[:idx], " \t\"'{[")
	if !matchesSensitiveKey(key, extraKeys) {
		return "", false
	}

	if strings.HasPrefix(line[idx:], "=>") {
		idx++
	}
	rest := line[idx+1:]
	trimmed := strings.TrimLeft(rest, " \t")
	spaces := rest[:len(rest)-len(trimmed)]
	if trimmed == "" {
		return line, true
	}
	value, suffix := splitSecretValue(trimmed, openQuote(line[:idx+1], 0))
	return line[:idx+1] + spaces + redactSecretLiteral(value) + redactInlineSecrets(suffix, extraKeys), true
}

func splitSecretValue(s string, open byte) (value, suffix string) {
	if len(s) == 0 {
		return "", ""
	}
	stops := ",;&"
	if s[0] == '\'' || s[0] == '"' {
		stops += " \t}]"
	}
	end := valueEnd(s, stops, open)
	return strings.TrimRight(s[:end], " \t"), s[end:]
}

// closes reports that s starts with the quote open, or with the end of quotes
// within it: one at the end of a word.
func closes(s string, open byte) bool {
	return s[0] == open || (s[0] == '"' || s[0] == '\'') && (len(s) == 1 || s[1] == open || strings.IndexByte(spaces+",;)]}", s[1]) >= 0)
}

// valueEnd is where the value ends that s starts with: at one of stops outside its
// quotes, or where the quote open ends, which the text around the value is in.
func valueEnd(s, stops string, open byte) int {
	if (s == "" || s[0] != open) && opensQuote(s) {
		return len(s)
	}
	start := 0
	if s != "" && s[0] != open {
		start = closingQuote(s) + 1
	}
	for i := start; i < len(s); i++ {
		n := separator(s[i:])
		switch {
		case open != 0 && closes(s[i:], open), strings.IndexByte(stops, s[i]) >= 0, endsCommand(s[i:], n):
			return i
		case n > 0:
			if stop := strings.IndexAny(s[i:i+n], stops); stop > 0 {
				return i + stop
			}
			i += n - 1
		case s[i] == '\\' && i+1 < len(s) && s[i+1] != open:
			i++
		case open == 0:
			i += max(0, closingQuote(s[i:]))
		}
	}
	return len(s)
}

func redactSecretLiteral(s string) string {
	if s == maskedSecret || strings.EqualFold(s, "digest "+maskedSecret) {
		return s
	}
	if enclosed(s) {
		return s[:1] + PrintableSecret(s[1:len(s)-1]) + s[:1]
	}
	if strings.ContainsAny(s, "\"'\\") {
		return maskedSecret
	}
	return PrintableSecret(s)
}

func redactInlineSecrets(line string, extraKeys []string) string {
	line = inlineAuthorizationPattern.ReplaceAllStringFunc(line, func(match string) string {
		parts := inlineAuthorizationPattern.FindStringSubmatch(match)
		if len(parts) != 5 || parts[4] == maskedSecret {
			return match
		}
		return parts[1] + parts[2] + parts[3] + " " + printableValue(parts[4])
	})
	return redactValues(line, inlineKeyValuePattern, extraKeys)
}

func redactValues(text string, pattern *regexp.Regexp, extraKeys []string) string {
	var out strings.Builder
	open := byte(0)
	for {
		match := pattern.FindStringSubmatchIndex(text)
		if match == nil {
			out.WriteString(text)
			return out.String()
		}
		out.WriteString(text[:match[1]])
		open = openQuote(text[:match[1]], open)
		rest := text[match[1]:]
		if pattern == secretFlagPattern {
			end := valueEnd(rest, spaces, open)
			out.WriteString(maskedSecret)
			text = rest[end:]
			continue
		}
		key := text[match[2]:match[3]]
		if matchesSensitiveKey(key, extraKeys) && (!strings.EqualFold(key, "pwd") || !isFolder(text[:match[0]], rest)) {
			if isAuthorization(key) && closingQuote(rest) < 0 {
				scheme := schemePattern.FindString(rest)
				out.WriteString(scheme)
				rest = rest[len(scheme):]
			}
			end := valueEnd(rest, " \t\r\n,;&}]", open)
			out.WriteString(redactSecretLiteral(rest[:end]))
			rest = rest[end:]
		}
		text = rest
	}
}
