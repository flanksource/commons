package logger

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

const maskedSecret = "****"

var (
	privateKeyPattern = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY.*?(?:-----END [A-Z ]*-----|$)`)
	// tokenPattern are the shapes of well-known tokens. Those with a short prefix
	// must start a word.
	tokenPattern = regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{10,}|github_pat_\w{10,}|glpat-[\w-]{10,}|(^|[^A-Za-z0-9])((?:AKIA|ASIA)[A-Z0-9]{16}|xox[a-z]-[\w-]{10,}|npm_[A-Za-z0-9]{20,}|eyJ[\w-]{8,}\.[\w-]+(?:\.[\w-]*)?|sk[-_][\w-]{16,})`)
	// userInfoPattern is the user and password in a URL. The password ends at the
	// last @ before the path.
	userInfoPattern = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*)://([^/?#\s:]*)(?::([^/\s]+))?@`)

	// assignmentPattern is a name with a value after it: NAME=value, "name":value
	// or Name: value.
	assignmentPattern = regexp.MustCompile(`([\w.-]+)(?:(?:\\?["'])?=|\\?["']\s*:\s*|:\s+)`)
	cookiesPattern    = regexp.MustCompile(`^[^\s"';]+(?:;\s*[^\s"';]+)*`)
	schemePattern     = regexp.MustCompile(`(?i)^["']?(?:basic|bearer|digest|negotiate|token|apikey)\s+`)
	bearerPattern     = regexp.MustCompile(`(?i)\b(bearer\s+)[^\s"']{8,}`)
	// joinedHeaderPattern is a header whose value follows it at once.
	joinedHeaderPattern = regexp.MustCompile(`((?:-H|--header)[= ]?["']?)([\w-]+):([^\s"']+)`)
	flagPattern         = regexp.MustCompile(`^--?[A-Za-z]`)

	userFlags   = []string{"-u", "--user", "--proxy-user"}
	headerFlags = []string{"-H", "--header", "--proxy-header"}
	// passwordFlags are the short flags by which tools take a password.
	passwordFlags = map[string]string{"sshpass": "-p", "mongo": "-p", "mongosh": "-p", "redis-cli": "-a", "valkey-cli": "-a"}
	mysqlPattern  = regexp.MustCompile(`^(?:mysql|mariadb)(?:dump|admin|import|check|show|slap|sh|binlog|-[a-z]+)?$`)
)

// stripSecretShapes masks what is a secret wherever it stands: private keys and
// the tokens of well-known services.
func stripSecretShapes(text string) string {
	text = privateKeyPattern.ReplaceAllString(text, maskedSecret)
	return tokenPattern.ReplaceAllStringFunc(text, func(match string) string {
		groups := tokenPattern.FindStringSubmatch(match)
		if strings.HasPrefix(groups[2], "sk") && !strings.ContainsAny(groups[2], "0123456789") {
			return match // such as sk-learn-contrib-examples
		}
		return groups[1] + maskedSecret
	})
}

// stripURLPasswords masks the passwords of the URLs in text, and with users also
// the user of a web URL, which may be the token.
func stripURLPasswords(text string, users bool) string {
	return userInfoPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := userInfoPattern.FindStringSubmatch(match)
		switch {
		case users && strings.Contains(strings.ToLower(parts[1]), "http"):
			return parts[1] + "://" + maskedSecret + "@"
		case parts[3] != "":
			return parts[1] + "://" + parts[2] + ":" + maskedSecret + "@"
		}
		return match
	})
}

// StripSecretsFromCommand removes the secrets of a command line as ps or a shell
// shows it, its arguments joined by spaces, or of a path, and keeps the rest as
// it was. Besides what StripSecrets finds, it knows how programs are given a
// secret: by a flag such as --npm-token, by NAME=value, -u user:password, or -p
// of a MySQL client. An argument with spaces of its own is masked whole only
// when it is quoted. Secrets are masked in full, not as by PrintableSecret.
func StripSecretsFromCommand(line string) string {
	line = stripURLPasswords(stripSecretShapes(line), true)
	line = bearerPattern.ReplaceAllString(line, "${1}"+maskedSecret)
	line = joinedHeaderPattern.ReplaceAllStringFunc(line, func(match string) string {
		parts := joinedHeaderPattern.FindStringSubmatch(match)
		if !secretName(parts[2], true) {
			return match
		}
		return parts[1] + parts[2] + ": " + parts[3]
	})
	return stripAssignments(stripFlags(line))
}

// StripSecretsFromArgs is a copy of args, which may start with the program's
// name, with the secrets removed that StripSecretsFromCommand removes. It knows
// where each argument ends.
func StripSecretsFromArgs(args []string) []string {
	stripped := slices.Clone(args)
	var state commandMask
	for i, arg := range args {
		stripped[i] = state.argument(arg, false)
	}
	return stripped
}

type commandMask struct {
	tool, flag, pending string
	attached            bool
}

func (m *commandMask) argument(raw string, shell bool) string {
	arg, quote := raw, ""
	if shell && enclosed(raw) {
		arg, quote = raw[1:len(raw)-1], raw[:1]
	}
	previous := m.pending
	m.pending = ""
	switch {
	case previous != "" && (previous == m.flag || secretFlag(previous)):
		if shell {
			return maskValue(raw)
		}
		return maskedSecret
	case slices.Contains(userFlags, previous) && !flagPattern.MatchString(arg):
		return quote + m.userPassword(arg) + quote
	case slices.Contains(headerFlags, previous) && (!shell || quote != ""):
		return quote + stripHeader(arg) + quote
	case shell && previous == "-c" && quote != "":
		return quote + StripSecretsFromCommand(arg) + quote
	}

	tool := path.Base(arg)
	if flag, attached := passwordFlag(tool); flag != "" || tool == "curl" || tool == "docker" {
		m.tool, m.flag, m.attached = tool, flag, attached
	}
	switch {
	case m.attached && isAttachedPassword(arg):
		return quote + "-p" + maskedSecret + quote
	case m.tool == "curl" && isAttachedUser(arg):
		return quote + "-u" + m.userPassword(arg[2:]) + quote
	case arg != "" && (arg == m.flag || secretFlag(arg) || slices.Contains(userFlags, arg) || slices.Contains(headerFlags, arg) || arg == "-c"):
		m.pending = arg
		return raw
	}
	return quote + m.stripArg(arg, shell, quote != "") + quote
}

func (m commandMask) stripArg(arg string, shell, quoted bool) string {
	if header, ok := strings.CutPrefix(arg, "-H"); ok && header != "" && !strings.HasPrefix(header, "=") && (!shell || quoted || enclosed(header)) {
		return "-H" + stripHeader(header)
	}
	name, value, ok := strings.Cut(arg, "=")
	switch {
	case !ok || strings.ContainsAny(name, " \t\n?"):
	case slices.Contains(headerFlags, name) && (!shell || quoted || enclosed(value)):
		return name + "=" + stripHeader(value)
	case slices.Contains(userFlags, name):
		return name + "=" + m.userPassword(value)
	case secretAssignment(name):
		if shell && !quoted {
			return name + "=" + maskValue(value)
		}
		return name + "=" + maskedSecret
	}
	if shell {
		return arg
	}
	return StripSecretsFromCommand(arg)
}

func stripHeader(header string) string {
	if enclosed(header) {
		return header[:1] + stripHeader(header[1:len(header)-1]) + header[:1]
	}
	if name, _, ok := strings.Cut(header, ":"); ok && secretName(strings.TrimSpace(name), true) {
		return name + ": " + maskedSecret
	}
	return StripSecretsFromCommand(header)
}

// secretFlag reports a flag whose next argument is a secret.
func secretFlag(word string) bool {
	return flagPattern.MatchString(word) && !strings.Contains(word, "=") && !strings.HasPrefix(word, "--no-") && secretAssignment(word)
}

func secretAssignment(name string) bool {
	return !strings.EqualFold(name, "--key-id") && secretName(name, true)
}

// passwordFlag is the short flag by which tool takes a password, and whether the
// password may be attached to it; empty when it has none.
func passwordFlag(tool string) (flag string, attached bool) {
	tool = path.Base(tool)
	if mysqlPattern.MatchString(tool) {
		return "-p", true
	}
	return passwordFlags[tool], tool == "sshpass"
}

func isAttachedPassword(word string) bool { return strings.HasPrefix(word, "-p") && len(word) > 2 }
func isAttachedUser(word string) bool     { return strings.HasPrefix(word, "-u") && len(word) > 2 }

func (m commandMask) userPassword(value string) string {
	quote := ""
	if enclosed(value) {
		quote, value = value[:1], value[1:len(value)-1]
	}
	user, _, ok := strings.Cut(value, ":")
	if !ok || m.tool == "docker" || m.tool != "curl" && strings.Contains(value, "://") {
		return quote + stripURLPasswords(value, true) + quote
	}
	return quote + user + ":" + maskedSecret + quote
}

func stripAssignments(text string) string {
	var out strings.Builder
	for {
		found := assignmentPattern.FindStringSubmatchIndex(text)
		if found == nil {
			return out.String() + text
		}
		before, name, rest := text[:found[2]], text[found[2]:found[3]], text[found[1]:]
		out.WriteString(text[:found[1]])
		// PWD is the shell's folder, and the password of a connection string.
		if secretAssignment(name) || strings.EqualFold(name, "pwd") && !strings.HasPrefix(rest, "/") {
			inURL := strings.Contains(before[strings.LastIndexAny(before, " \t\n")+1:], "?")
			kept, value := assignedValue(name, rest, inURL)
			out.WriteString(kept + maskValue(value))
			rest = rest[len(kept)+len(value):]
		}
		text = rest
	}
}

// maskValue masks value and keeps its quotes.
func maskValue(value string) string {
	switch {
	case value == "":
		return ""
	case value[0] == '\'' || value[0] == '"':
		return value[:1] + maskedSecret + value[:1]
	}
	return maskedSecret
}

func maskedBeforeQuote(s string) bool {
	return strings.HasPrefix(s, maskedSecret+"\"") || strings.HasPrefix(s, maskedSecret+"'")
}

// assignedValue is the value of name that rest starts with, and the scheme
// before it, which is no secret.
func assignedValue(name, rest string, inURL bool) (scheme, value string) {
	if maskedBeforeQuote(rest) {
		return "", maskedSecret
	}
	if strings.HasSuffix(strings.ToLower(name), "cookie") && !strings.HasPrefix(rest, "\"") && !strings.HasPrefix(rest, "'") {
		return "", cookiesPattern.FindString(rest)
	}
	if !strings.HasPrefix(rest, `"`) && !strings.HasPrefix(rest, "'") {
		scheme = schemePattern.FindString(rest)
	}
	value = rest[len(scheme):]
	stops := " \t\r\n|;"
	if inURL {
		stops += "&"
	}
	if strings.HasPrefix(value, "\"") || strings.HasPrefix(value, "'") {
		stops += ",}]"
	}
	return scheme, value[:valueEnd(value, stops)]
}

// valueEnd scans one shell word, including adjacent quoted and escaped fragments.
func valueEnd(s, stops string) int {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && quote != '\'' && i+1 < len(s):
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case strings.IndexByte(stops, c) >= 0 || c == '&' && strings.HasPrefix(s[i:], "&&"):
			return i
		}
	}
	return len(s)
}

func enclosed(s string) bool {
	return len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0]
}

func stripFlags(line string) string {
	var out strings.Builder
	var state commandMask
	for len(line) > 0 {
		end := valueEnd(line, " \t\r\n|;")
		if end > 0 {
			out.WriteString(state.argument(line[:end], true))
			line = line[end:]
			continue
		}
		if strings.HasPrefix(line, "&&") {
			out.WriteByte(line[0])
			line = line[1:]
		}
		if strings.ContainsRune("|;\n&", rune(line[0])) {
			state = commandMask{}
		}
		out.WriteByte(line[0])
		line = line[1:]
	}
	return out.String()
}
