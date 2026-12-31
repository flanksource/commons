package logger

import (
	"regexp"
	"slices"
	"strings"
)

var (
	// secretWords make a name one of a secret wherever they stand in it, as
	// single words: AWS_ACCESS_KEY_ID, --db-password.
	secretWords = []string{"token", "password", "passwd", "passphrase", "pass", "secret", "key", "apikey", "credential", "credentials", "authorization", "sessid", "sessionid", "signature"}
	// secretEndings do so written together with what is before them: PGPASSWORD,
	// accessToken.
	secretEndings = []string{"token", "password", "passwd", "passphrase", "secret", "apikey", "accesskey", "privatekey", "secretkey", "sshpass"}
	// lastSecretWords do so only as the last word: SESSION_COOKIE, not cookie_count.
	lastSecretWords = []string{"cookie", "jwt", "bearer"}
	// shortSecretWords do so only as the last word too, and alone are ordinary
	// words of a message.
	shortSecretWords = []string{"auth", "pat", "dsn", "cred", "creds"}
	// harmlessLastWords say where a secret is, or of which kind, and not what it is.
	harmlessLastWords = []string{"file", "path", "dir", "type", "stdin"}
	encodingWords     = []string{"base64", "b64", "pem", "json"}
	qualifiedPlurals  = []string{"tokens", "keys", "secrets", "passwords"}
	// plainNamePattern is a name of a variable, field or flag, not a message.
	plainNamePattern = regexp.MustCompile(`^[\w.\-'"{}\[\]]+$`)
	pluralQualifiers = []string{"api", "access", "auth", "private", "secret", "client"}
)

// secretName reports a name whose value is a secret, for IsSensitiveLogKey and
// for the names of variables and flags. alone allows the short words by
// themselves, where nothing but names stands.
func secretName(name string, alone bool) bool {
	name = strings.ToLower(name)
	if isNonSensitiveKey(normalizeSensitiveKey(name)) || !plainNamePattern.MatchString(name) {
		return false
	}
	words := nameWords(name)
	for len(words) > 1 && slices.Contains(encodingWords, words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	if len(words) == 0 || slices.Contains(harmlessLastWords, words[len(words)-1]) {
		return false
	}
	alone = alone || len(words) > 1
	for i, word := range words {
		before, after := "", ""
		if i > 0 {
			before = words[i-1]
		}
		if i < len(words)-1 {
			after = words[i+1]
		}
		switch {
		case word == "key" && (before == "public" || before == "cache"):
		case slices.Contains(secretWords, word),
			slices.ContainsFunc(secretEndings, func(ending string) bool { return strings.HasSuffix(word, ending) }),
			word == "pwd" && len(words) > 1,
			word == "webhook" && alone,
			word == "auth" && (after == "config" || after == "header"),
			word == "connection" && after == "string", word == "connectionstring",
			slices.Contains(qualifiedPlurals, word) && slices.Contains(pluralQualifiers, before):
			return true
		case after == "" && (slices.Contains(lastSecretWords, word) || alone && slices.Contains(shortSecretWords, word)):
			return true
		}
	}
	return false
}

// nameWords are the words of a name in lower case, without the numbers that tell
// names of one kind apart, such as in TOKEN2 and DEPLOY_KEY_2.
func nameWords(name string) []string {
	var words []string
	for _, word := range strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune("_-.'\"{}[]", r) }) {
		if !slices.Contains(encodingWords, word) {
			word = strings.TrimRight(word, "0123456789")
		}
		if word != "" {
			words = append(words, word)
		}
	}
	return words
}
