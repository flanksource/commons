package logger

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"

	"github.com/flanksource/commons/collections"
	"github.com/flanksource/commons/logger/httpretty"
)

const (
	jsonString = `"(?:[^"\\]|\\.)*(?:"|\\?$)`

	// xmlSection matches a CDATA section, comment or processing instruction, none
	// of which ends the character data of the element it is in.
	xmlSection = `<!\[CDATA\[.*?(?:\]\]>|$)|<!--.*?(?:-->|$)|<\?.*?(?:\?>|$)`

	// maxXMLSectionDepth bounds the rescans of markup nested in sections, which
	// would otherwise be quadratic in the size of the body.
	maxXMLSectionDepth = 4
)

var (
	urlPattern = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>]+`)

	// jsonValuePattern matches a key with a string, string array or number value,
	// or else a lone string such as an array element. The value may be cut off by
	// the end of the text, as bodies are logged up to a size limit.
	jsonValuePattern = regexp.MustCompile(`(?s)"((?:[^"\\]|\\.)*)"(\s*:\s*)(` + jsonString +
		`|\[(?:\s*` + jsonString + `\s*,?)+\s*\]?|-?\d[\d.eE+-]*)|` + jsonString)

	// assertionPattern matches a SAML or JWT assertion in plain text. It is a
	// credential on the wire but an ordinary word in a log, so StripSecrets
	// leaves it alone.
	assertionPattern = regexp.MustCompile(`(?i)([a-z0-9_.-]*assertion["']?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&}]+)`)

	// signaturePattern matches the signature of a presigned URL that does not parse.
	signaturePattern = regexp.MustCompile(`(?i)([?&]sig=)[^\s&#"'<>]+`)

	// xmlElementPattern matches an opening tag's name and attributes, and the
	// character data that follows it. Either may be cut off by the end of the text.
	xmlElementPattern = regexp.MustCompile(`(?s)<([\w:.-]+)((?:\s(?:"[^"<]*(?:"|$)|'[^'<]*(?:'|$)|[^<>])*)?)(>|$)((?:` + xmlSection + `|[^<]+)*)`)

	xmlAttributePattern = regexp.MustCompile(`([\w:.-]+)(\s*=\s*)("[^"]*(?:"|$)|'[^']*(?:'|$)|[^\s"']+)`)

	xmlTextPattern = regexp.MustCompile(`(?s)` + xmlSection + `|[^<]+`)
)

func init() {
	httpretty.SetRedactor(httpretty.Redactor{
		Header: func(name string) bool { return collections.MatchItems(name, CommonRedactedHeaders...) },
		Text:   redactHTTPText,
		URL:    redactURL,
		Body:   redactHTTPBody,
		Path:   IsSensitivePath,
	})
}

func isSensitiveHTTPKey(key string) bool {
	return IsSensitiveKey(key) || IsSensitiveLogKey(key) || strings.EqualFold(key, "sig")
}

func redactHTTPText(text string) string {
	text = assertionPattern.ReplaceAllString(StripSecrets(redactURLs(text)), "${1}****")
	return signaturePattern.ReplaceAllString(text, "${1}****")
}

// redactHTTPBody detects JSON and XML from the content, as the credential
// endpoints of cloud providers do not all declare the right media type.
func redactHTTPBody(mediatype, body string) string {
	switch trimmed := strings.TrimSpace(body); {
	case strings.HasPrefix(trimmed, "{"), strings.HasPrefix(trimmed, "["):
		return redactJSONText(body)
	case strings.HasPrefix(trimmed, "<"):
		return redactXMLText(body, 0)
	case mediatype == "application/x-www-form-urlencoded":
		return redactQuery(body, isSensitiveHTTPKey)
	default:
		return redactHTTPText(body)
	}
}

func redactURLs(text string) string {
	return urlPattern.ReplaceAllStringFunc(text, redactURL)
}

func redactURL(raw string) string {
	uri, err := url.Parse(raw)
	if err != nil {
		return "[redacted: invalid URL]"
	}
	query := redactQuery(uri.RawQuery, isSensitiveHTTPKey)
	if query == uri.RawQuery && uri.User == nil {
		return raw
	}
	uri.RawQuery = query
	return uri.Redacted()
}

// redactQuery masks the values of sensitive keys, keeping every other pair as
// it was sent.
func redactQuery(raw string, sensitive func(key string) bool) string {
	pairs := strings.Split(raw, "&")
	for i, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || value == "" {
			continue
		}
		name, err := url.QueryUnescape(key)
		if err != nil {
			name = key
		}
		if !sensitive(strings.TrimSpace(name)) {
			continue
		}
		if decoded, err := url.QueryUnescape(value); err == nil {
			value = decoded
		}
		pairs[i] = key + "=" + url.QueryEscape(PrintableSecret(value))
	}
	return strings.Join(pairs, "&")
}

// redactXMLText redacts markup that is nested in depth sections.
func redactXMLText(text string, depth int) string {
	var out strings.Builder
	end := 0
	// Matching a tag again on its own could split it differently, as the pattern
	// treats the end of the text as the end of a truncated body.
	for _, m := range xmlElementPattern.FindAllStringSubmatchIndex(text, -1) {
		name := text[m[2]:m[3]]
		out.WriteString(text[end:m[3]])
		out.WriteString(redactXMLAttributes(text[m[4]:m[5]]))
		out.WriteString(text[m[6]:m[7]])
		out.WriteString(redactXMLContent(name, text[m[8]:m[9]], depth))
		end = m[1]
	}
	return out.String() + text[end:]
}

func redactXMLAttributes(attributes string) string {
	return xmlAttributePattern.ReplaceAllStringFunc(attributes, func(match string) string {
		parts := xmlAttributePattern.FindStringSubmatch(match)
		value := html.UnescapeString(strings.Trim(parts[3], `"'`))
		redacted := redactURLs(value)
		if isSensitiveHTTPKey(parts[1]) {
			redacted = PrintableSecret(value)
		}
		if redacted == value {
			return match
		}
		return parts[1] + parts[2] + `"` + html.EscapeString(redacted) + `"`
	})
}

// redactXMLContent redacts the character data of an element, which mixes escaped
// text and sections.
func redactXMLContent(name, content string, depth int) string {
	if isSensitiveHTTPKey(name) {
		value := strings.TrimSpace(xmlTextPattern.ReplaceAllStringFunc(content, func(chunk string) string {
			if _, data, _, ok := cutXMLSection(chunk); ok {
				return data
			}
			return html.UnescapeString(chunk)
		}))
		if value == "" {
			return content
		}
		return html.EscapeString(PrintableSecret(value))
	}
	return xmlTextPattern.ReplaceAllStringFunc(content, func(chunk string) string {
		if opener, data, terminator, ok := cutXMLSection(chunk); ok {
			return opener + redactXMLSection(data, depth) + terminator
		}
		value := html.UnescapeString(chunk)
		if redacted := redactURLs(value); redacted != value {
			return html.EscapeString(redacted)
		}
		return chunk
	})
}

// redactXMLSection redacts the content of a section, which may mix markup with
// JSON or text. Markup goes before text, whose rules could consume part of a tag.
func redactXMLSection(data string, depth int) string {
	if depth == maxXMLSectionDepth {
		return "****"
	}
	switch trimmed := strings.TrimSpace(data); {
	case strings.HasPrefix(trimmed, "<"):
		return redactXMLText(data, depth+1)
	case strings.HasPrefix(trimmed, "{"), strings.HasPrefix(trimmed, "["):
		return redactXMLText(redactJSONText(data), depth+1)
	default:
		return redactHTTPText(redactXMLText(data, depth+1))
	}
}

// cutXMLSection splits a section into its delimiters and content. The terminator
// is empty when the section is cut off by the end of the text.
func cutXMLSection(chunk string) (opener, data, terminator string, ok bool) {
	for _, section := range [][2]string{{"<![CDATA[", "]]>"}, {"<!--", "-->"}, {"<?", "?>"}} {
		data, ok := strings.CutPrefix(chunk, section[0])
		if !ok {
			continue
		}
		if trimmed, terminated := strings.CutSuffix(data, section[1]); terminated {
			return section[0], trimmed, section[1], true
		}
		return section[0], data, "", true
	}
	return "", "", "", false
}

func redactJSONText(text string) string {
	return jsonValuePattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := jsonValuePattern.FindStringSubmatch(match)
		if parts[2] == "" {
			return redactJSONValue(false, match)
		}
		return `"` + parts[1] + `"` + parts[2] + redactJSONValue(isSensitiveJSONKey(parts[1]), parts[3])
	})
}

// isSensitiveJSONKey classifies a key by its decoded spelling; one that does not
// decode is treated as sensitive.
func isSensitiveJSONKey(raw string) bool {
	key, err := decodeJSONString(`"` + raw + `"`)
	return err != nil || isSensitiveHTTPKey(key)
}

func redactJSONValue(sensitive bool, value string) string {
	if !strings.HasPrefix(value, `"`) {
		switch {
		case !sensitive:
			return redactJSONText(value)
		case strings.HasPrefix(value, "["):
			return `["****"]`
		}
		return `"****"`
	}
	decoded, err := decodeJSONString(value)
	if err != nil {
		return `"****"`
	}
	var redacted string
	if sensitive {
		redacted = PrintableSecret(decoded)
	} else if trimmed := strings.TrimSpace(decoded); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		redacted = redactJSONText(decoded)
	} else {
		redacted = redactURLs(decoded)
	}
	if redacted == decoded {
		return value
	}
	return encodeJSONString(redacted)
}

// decodeJSONString decodes a string literal, dropping an escape sequence that
// was cut in half when the literal is not terminated.
func decodeJSONString(literal string) (string, error) {
	var decoded string
	err := json.Unmarshal([]byte(literal), &decoded)
	if err == nil {
		return decoded, nil
	}
	const longestEscape = len(`\u0000`)
	for cut := 0; cut < longestEscape && cut < len(literal); cut++ {
		if json.Unmarshal([]byte(literal[:len(literal)-cut]+`"`), &decoded) == nil {
			return decoded, nil
		}
	}
	return "", fmt.Errorf("decode JSON string of %d bytes: %w", len(literal), err)
}

func encodeJSONString(text string) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		panic(fmt.Errorf("encode redacted JSON string: %w", err))
	}
	return strings.TrimSuffix(out.String(), "\n")
}
