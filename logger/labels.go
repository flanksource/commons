package logger

import (
	"regexp"
	"strings"
)

var (
	// labelPattern is what a text calls a secret, and how the value follows it:
	// after a separator, after "is", or at once.
	labelPattern = regexp.MustCompile(`(?i)(?:^|[\s"'(\[{:,])` +
		`(?:(?:api|access|private|secret|signing|client|auth)[ _-]?(?:key|token|secret|password)|password|passwd|passphrase|secret|token)["']?`)
	labelTargetPattern    = regexp.MustCompile(`(?i)^[ \t]+for (?:'[^'\n]*'|"[^"\n]*"|[^\s:]+(?: [^\s:]+){0,2}):[ \t]+`)
	labelSeparatorPattern = regexp.MustCompile(`^(?:[ \t]*(?:=>|:=)[ \t]*|[ \t]+=[ \t]+|[ \t]*:[ \t]+)`)
	labelIsPattern        = regexp.MustCompile(`(?i)^[ \t]+(?:is[ \t]+)?`)
	// codePattern is an expression of a program, such as token := parse(x).
	codePattern = regexp.MustCompile(`^(?:[({\[=>]|[A-Za-z_$][\w$]*[.({\[]|range$)`)

	letterPattern = regexp.MustCompile(`[A-Za-z0-9]`)
	bearerPattern = regexp.MustCompile(`(?i)\bbearer[ \t]+`)
	// bearerWordPattern is what follows the word in a text about bearer tokens.
	bearerWordPattern = regexp.MustCompile(`(?i)^(?:--.*|(?:realm|scope|error)=.*|(?:tokens?|auth|authentication|authorization|credentials?|schemes?|headers?|formats?|types?|methods?|is|was|of|or|and|not|only|from|for|in|the|an?|to|with|required|missing|invalid|expired|error)[.,:;!?)]*)$`)

	// ordinaryPattern are words with digits or symbols that are no secret: numbers
	// with a unit, versions, addresses, files, names of code and of resources, and
	// algorithms.
	ordinaryPattern = regexp.MustCompile(`^(?:v?\d[\d.]*[A-Za-z]{0,4}|[\w.+-]+@[\w-]+\.[\w.-]+|[\w-]+(?:\.[A-Za-z]\w*)+(?::\d+)*|[a-z0-9]+(?:[-_][a-z0-9]+)+|` +
		`(?i:oauth\d|sha\d+|md5|ed25519|rsa\d+|aes\d+|argon2\w*|base\d+\w*|utf\d+|x509|pkcs\d+))$`)
)

// stripLabels masks the secrets that a text gives in words: "password => x", "api
// key: x", or "Password for me: x". Where nothing but a space or "is"
// is between, only a word that cannot be ordinary text is masked.
func stripLabels(text string, redact func(string) string) string {
	return stripAfter(text, labelPattern, redact, func(rest string) int {
		separator := labelTargetPattern.FindString(rest)
		if separator == "" {
			separator = labelSeparatorPattern.FindString(rest)
		}
		if separator != "" {
			if word, quoted := labelled(rest[len(separator):]); word == "" || !quoted && codePattern.MatchString(word) {
				return -1
			}
			return len(separator)
		}
		separator = labelIsPattern.FindString(rest)
		if word, _ := labelled(rest[len(separator):]); separator == "" || !unordinary(word) {
			return -1
		}
		return len(separator)
	})
}

// stripBearer masks the token after the word Bearer, however short.
func stripBearer(text string, redact func(string) string) string {
	return stripAfter(text, bearerPattern, redact, func(rest string) int {
		if word, _ := labelled(rest); !letterPattern.MatchString(word) || bearerWordPattern.MatchString(word) {
			return -1
		}
		return 0
	})
}

// stripAfter masks the value after each match of pattern. find gives where the
// value starts in the rest of the text, or -1 when none does.
func stripAfter(text string, pattern *regexp.Regexp, redact func(string) string, find func(rest string) int) string {
	var out strings.Builder
	for {
		match := pattern.FindStringIndex(text)
		if match == nil {
			return out.String() + text
		}
		out.WriteString(text[:match[1]])
		text = text[match[1]:]
		start := find(text)
		if start < 0 {
			continue
		}
		value, quoted := labelled(text[start:])
		out.WriteString(text[:start])
		text = text[start:]
		if strings.Contains(value, maskedSecret) {
			continue
		}
		if quoted {
			out.WriteString(text[:1] + redact(value) + text[:1])
			text = text[len(value)+2:]
		} else {
			out.WriteString(redact(value))
			text = text[len(value):]
		}
	}
}

// labelled is the value that rest starts with: what is in its quotes, or a word.
func labelled(rest string) (value string, quoted bool) {
	if end := closingQuote(rest); end > 0 {
		return rest[1:end], true
	}
	if end := strings.IndexAny(rest, spaces+`"'`); end >= 0 {
		return rest[:end], false
	}
	return rest, false
}

// unordinary reports a word that cannot be one of a text: it has a digit or a
// symbol among its letters, and is none of what has them there.
func unordinary(word string) bool {
	word = strings.Trim(word, ".,:;!?()[]{}")
	return len(word) >= 6 && !strings.ContainsAny(word, "/\\=<>(){}*&%") && word[0] != '-' && word[0] != '$' &&
		strings.ContainsAny(strings.ToLower(word), "abcdefghijklmnopqrstuvwxyz") && strings.ContainsAny(word, "0123456789!@#$^~") &&
		!ordinaryPattern.MatchString(word)
}
