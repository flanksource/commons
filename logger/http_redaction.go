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

const jsonString = `"(?:[^"\\]|\\.)*(?:"|\\?$)`

var (
	urlPattern = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>]+`)

	// jsonPairPattern matches a key with a string, string array or number value.
	// The value may be cut off by the end of the text, as bodies are logged up
	// to a size limit.
	jsonPairPattern = regexp.MustCompile(`(?s)"((?:[^"\\]|\\.)*)"(\s*:\s*)(` + jsonString +
		`|\[(?:\s*` + jsonString + `\s*,?)+\s*\]?|-?\d[\d.eE+-]*)`)

	// assertionPattern matches a SAML or JWT assertion in plain text. It is a
	// credential on the wire but an ordinary word in a log, so StripSecrets
	// leaves it alone.
	assertionPattern = regexp.MustCompile(`(?i)([a-z0-9_.-]*assertion["']?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&}]+)`)

	xmlElementPattern = regexp.MustCompile(`<([\w:.-]+)((?:\s[^<>]*)?)>([^<]+)`)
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
	return assertionPattern.ReplaceAllString(StripSecrets(redactURLs(text)), "${1}****")
}

// redactHTTPBody detects JSON and XML from the content, as the credential
// endpoints of cloud providers do not all declare the right media type.
func redactHTTPBody(mediatype, body string) string {
	switch trimmed := strings.TrimSpace(body); {
	case strings.HasPrefix(trimmed, "{"), strings.HasPrefix(trimmed, "["):
		return redactJSONText(body)
	case strings.HasPrefix(trimmed, "<"):
		return redactXMLText(body)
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
	uri.RawQuery = redactQuery(uri.RawQuery, isSensitiveHTTPKey)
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

func redactXMLText(text string) string {
	return xmlElementPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := xmlElementPattern.FindStringSubmatch(match)
		value := html.UnescapeString(parts[3])
		redacted := redactURLs(value)
		if isSensitiveHTTPKey(parts[1]) && strings.TrimSpace(value) != "" {
			redacted = PrintableSecret(strings.TrimSpace(value))
		}
		if redacted == value {
			return match
		}
		return "<" + parts[1] + parts[2] + ">" + html.EscapeString(redacted)
	})
}

func redactJSONText(text string) string {
	return jsonPairPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := jsonPairPattern.FindStringSubmatch(match)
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
			return value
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
