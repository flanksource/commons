package logger

import "strings"

const spaces = " \t\r\n"

// word is what scanWord finds at the start of a text.
type word struct {
	end int
	// after is where the last separator of commands within the word ends, or 0.
	after int
}

// scanWord finds the end of one shell word, including adjacent quoted and escaped
// fragments, at one of stops outside those. A quote that nothing closes is a
// character like any other, as ps shows no quotes. For the same reason |, ; and &
// only end a word that has a space after them: without one they may be part of a
// password.
func scanWord(s, stops string) word {
	var w word
	for i := 0; i < len(s); i++ {
		n := separator(s[i:])
		switch {
		case strings.IndexByte(stops, s[i]) >= 0, endsCommand(s[i:], n):
			w.end = i
			return w
		case n > 0:
			if s[i:i+n] != "&" {
				w.after = i + n
			}
			i += n - 1
		case s[i] == '\\':
			i += escaped(s[i:]) - 1
		default:
			i += max(0, closingQuote(s[i:]))
		}
	}
	w.end = len(s)
	return w
}

// separator is how long the separator of commands is that s starts with.
func separator(s string) int { return len(s) - len(strings.TrimLeft(s, "|;&")) }

// endsCommand reports that s starts with a separator of n characters and a space,
// or with nothing after it.
func endsCommand(s string, n int) bool {
	return n > 0 && (n == len(s) || strings.IndexByte(spaces, s[n]) >= 0)
}

// escaped is how long the escape is that s starts with. A space before a flag is
// none: an argument that ps shows may end with a backslash.
func escaped(s string) int {
	if len(s) == 1 || strings.IndexByte(spaces, s[1]) >= 0 && flagPattern.MatchString(s[2:]) {
		return 1
	}
	return 2
}

// closingQuote is where the quote ends that s starts with, or -1.
func closingQuote(s string) int {
	if s == "" || s[0] != '"' && s[0] != '\'' {
		return -1
	}
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == s[0]:
			return i
		case s[i] == '\\' && s[0] == '"':
			i++
		}
	}
	return -1
}

// openQuote is the quote that is open at the end of text, when open was at its
// start, or 0. An apostrophe within a word opens none, and none lasts longer than
// its line.
func openQuote(text string, open byte) byte {
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\' && open != '\'':
			i++
		case c == '\n', c == open:
			open = 0
		case open == 0 && (c == '"' || c == '\'' && (i == 0 || !isWordByte(text[i-1]))):
			open = c
		}
	}
	return open
}

// opensQuote reports a value that starts with a quote that nothing closes, as in
// a line that was cut: all that follows is the value.
func opensQuote(value string) bool {
	return value != "" && (value[0] == '"' || value[0] == '\'') && closingQuote(value) < 0
}

func enclosed(s string) bool { return len(s) >= 2 && closingQuote(s) == len(s)-1 }

// plainBackslash stands, within the text of double quotes, for a backslash that
// escapes nothing there, so that requote gives it back as it was. No argument
// holds a zero byte.
const plainBackslash = "\x00"

var (
	unescaper = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\`, plainBackslash)
	escaper   = strings.NewReplacer(`\`, `\\`, `"`, `\"`, plainBackslash, `\`)
)

// unquote is the text of an argument that one pair of quotes holds, and the quote;
// any other argument is given as it is.
func unquote(raw string) (text, quote string) {
	if !enclosed(raw) {
		return raw, ""
	}
	text, quote = raw[1:len(raw)-1], raw[:1]
	if quote == `"` {
		text = unescaper.Replace(text)
	}
	return text, quote
}

func requote(text, quote string) string {
	if quote == `"` {
		text = escaper.Replace(text)
	}
	return quote + text + quote
}
