package logger

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	// minSecretValue keeps numbers and short words from being masked wherever
	// they occur.
	minSecretValue = 4
	// minSecretLine is the shortest line of a longer secret that is a form of it.
	minSecretLine = 8
	// minPrintedSecret is how many characters must be left of a secret that is
	// printed with ? for the others, to tell it from other text.
	minPrintedSecret = 4
	// minBase64Secret is the shortest secret that is looked for in Base64: a
	// shorter one leaves too few characters to tell it from other text.
	minBase64Secret = 12
)

// ordinaryValues say nothing secret, or are passwords that everybody knows.
// Masking them would garble other text.
var ordinaryValues = strings.Fields("true false none null auto always never enabled disabled default required optional basic " +
	"password postgres root admin test example")

// SecretsFromEnvironment are the values in env, of NAME=value pairs, that are
// worth masking wherever they occur, the longest first: those of variables named
// like a secret, as IsSensitiveLogKey has it, and URLs with a password, whatever
// their variable, with the password itself. Values that are ordinary words, or
// shorter than four characters, are left out.
func SecretsFromEnvironment(env []string) []string {
	secrets := []string{}
	add := func(value string) {
		if len(value) >= minSecretValue && !slices.Contains(ordinaryValues, strings.ToLower(value)) {
			secrets = append(secrets, value)
		}
	}
	for _, pair := range env {
		name, value, _ := strings.Cut(pair, "=")
		value = strings.TrimSpace(value)
		passwords := urlPasswords(value)
		if len(passwords) > 0 || secretName(name, true) {
			add(value)
		}
		for _, password := range passwords {
			add(password)
		}
	}
	return longestFirst(secrets)
}

// urlPasswords are the passwords of the URLs in text, as they are and unescaped.
// One that is the user's name too is no secret, though its URL is still found.
func urlPasswords(text string) []string {
	var passwords []string
	for _, found := range userInfoPattern.FindAllStringSubmatch(text, -1) {
		user, password := found[2], found[3]
		if password == "" {
			continue
		}
		if password == user {
			passwords = append(passwords, "")
			continue
		}
		passwords = append(passwords, password)
		if decoded, err := url.PathUnescape(password); err == nil {
			passwords = append(passwords, decoded)
		}
	}
	return passwords
}

func longestFirst(texts []string) []string {
	slices.SortFunc(texts, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b)) })
	return slices.Compact(texts)
}

// SecretForms are the texts in which the given secrets may be found, for
// StripKnownSecrets: each as it is, by its lines when it has several, escaped in
// JSON and in a URL, as ps prints it, and, when it is long enough, within
// Base64. They are secrets themselves.
func SecretForms(secrets ...string) []string {
	var forms []string
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret == "" {
			continue
		}
		forms = append(forms, formsOf(secret)...)
		if !strings.Contains(secret, "\n") {
			continue
		}
		for line := range strings.Lines(secret) {
			if line = strings.TrimSpace(line); len(line) >= minSecretLine {
				forms = append(forms, formsOf(line)...)
			}
		}
	}
	return longestFirst(forms)
}

func formsOf(secret string) []string {
	return slices.Concat(serializedCredentialForms(secret), printedForms(secret), urlForms(secret), base64Forms(secret))
}

// StripKnownSecrets masks each of forms, which SecretForms gives, in text.
func StripKnownSecrets(text string, forms []string) string {
	for _, form := range forms {
		text = strings.ReplaceAll(text, form, maskedSecret)
	}
	return text
}

func printable(b byte) bool { return b >= ' ' && b <= '~' }

// printedForms are how ps, and what reads its rows, may give a secret: runs of
// spaces as one, and a byte that is no printable ASCII as it is, as ?, or as an
// escape, by the system and its locale.
func printedForms(secret string) []string {
	kept := 0
	for i := range len(secret) {
		if printable(secret[i]) && secret[i] != ' ' {
			kept++
		}
	}
	if kept == len(secret) {
		return nil
	}
	forms := []string{strings.Join(strings.Fields(secret), " ")}
	add := func(secret string, show func(byte) string) {
		var form strings.Builder
		for i := range len(secret) {
			if printable(secret[i]) {
				form.WriteByte(secret[i])
			} else {
				form.WriteString(show(secret[i]))
			}
		}
		forms = append(forms, strings.Join(strings.Fields(form.String()), " "))
	}
	add(secret, func(b byte) string { return fmt.Sprintf("\\%03o", b) })
	add(secret, visForm)
	if kept < minPrintedSecret {
		return forms
	}
	for _, shownFrom := range []int{0x80, 0xa0, 0x100} {
		add(secret, func(b byte) string {
			if int(b) >= shownFrom {
				return string([]byte{b})
			}
			return "?"
		})
	}
	// One ? for each character, not for each byte.
	add(strings.Map(func(r rune) rune {
		if r > '~' {
			return 0x7f
		}
		return r
	}, secret), func(byte) string { return "?" })
	return forms
}

// visForm is a byte as the ps of macOS writes it.
func visForm(b byte) string {
	low := b & 0x7f
	switch {
	case b < 0x80 || b == 0xa0:
		return fmt.Sprintf("\\%03o", b)
	case low == 0x7f:
		return "M^?"
	case low < ' ':
		return "M^" + string(rune(low+'@'))
	}
	return "M-" + string(rune(low))
}

var percentEscapePattern = regexp.MustCompile(`%[0-9A-F]{2}`)

func urlForms(secret string) []string {
	var forms []string
	for _, form := range []string{url.QueryEscape(secret), url.PathEscape(secret)} {
		if form != secret {
			forms = append(forms, form, percentEscapePattern.ReplaceAllStringFunc(form, strings.ToLower))
		}
	}
	return forms
}

// base64Forms are the characters that secret alone decides in the Base64 of a
// text that holds it, for each of the three places it may start at.
func base64Forms(secret string) []string {
	if len(secret) < minBase64Secret {
		return nil
	}
	var forms []string
	for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		for before, skip := range []int{0, 2, 3} {
			encoded := encoding.EncodeToString(append(make([]byte, before), secret...))
			forms = append(forms, encoded[skip:(before+len(secret))*8/6])
		}
	}
	return forms
}
