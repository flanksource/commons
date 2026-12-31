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
	// joinedHeaderPattern is a header whose value follows it at once.
	joinedHeaderPattern = regexp.MustCompile(`((?:-H|--header)[= ]?["']?)([\w-]+):([^\s"']+)`)
	// scriptPattern is a flag of a shell that takes a command line.
	scriptPattern = regexp.MustCompile(`^-[a-z]*c$`)
	flagPattern   = regexp.MustCompile(`^--?[A-Za-z]`)

	userFlags   = []string{"-u", "--user", "--proxy-user"}
	headerFlags = []string{"-H", "--header", "--proxy-header"}
	// containerTools take a uid:gid by -u.
	containerTools = []string{"docker", "docker-compose", "podman", "nerdctl", "crictl", "kubectl"}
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
	return stripLabels(commandMask{}.line(stripAnywhere(line)), maskWhole)
}

func maskWhole(string) string { return maskedSecret }

// stripAnywhere masks what is a secret without the command around it.
func stripAnywhere(line string) string {
	line = stripDigest(stripURLPasswords(stripSecretShapes(line), true))
	line = joinedHeaderPattern.ReplaceAllStringFunc(line, func(match string) string {
		parts := joinedHeaderPattern.FindStringSubmatch(match)
		if !secretName(parts[2], true) {
			return match
		}
		return parts[1] + parts[2] + ": " + parts[3]
	})
	return stripBearer(line, maskWhole)
}

// StripSecretsFromArgs is a copy of args, which may start with the program's
// name, with the secrets removed that StripSecretsFromCommand removes. It knows
// where each argument ends.
func StripSecretsFromArgs(args []string) []string {
	stripped := slices.Clone(args)
	var state commandMask
	for i, arg := range args {
		stripped[i] = stripLabels(state.argument(stripAnywhere(arg), false), maskWhole)
	}
	return stripped
}

type commandMask struct {
	tool, flag, pending string
	attached            bool
	// depth is how many quotes hold the arguments.
	depth int
}

// maxDepth bounds quotes within quotes; what is deeper is masked as a whole.
const maxDepth = 24

func (m commandMask) line(line string) string {
	if m.depth++; m.depth > maxDepth {
		return maskedSecret
	}
	return stripAssignments(m.stripFlags(line))
}

// nested masks a command line that an argument holds.
func (m commandMask) nested(line string) string {
	m.pending = ""
	return m.line(line)
}

func (m *commandMask) argument(raw string, shell bool) string {
	if !shell {
		return m.masked(raw, "", false)
	}
	arg, quote := unquote(raw)
	masked := m.masked(arg, quote, true)
	if masked == arg {
		return raw
	}
	return requote(masked, quote)
}

// masked is arg, which quote held if a shell line had one, without its secrets.
func (m *commandMask) masked(arg, quote string, shell bool) string {
	previous := m.pending
	m.pending = ""
	switch {
	case previous != "" && (previous == m.flag || secretFlag(previous)):
		if shell && quote == "" {
			return maskValue(arg)
		}
		return maskedSecret
	case slices.Contains(userFlags, previous) && !flagPattern.MatchString(arg):
		return m.userPassword(arg)
	case slices.Contains(headerFlags, previous) && (!shell || quote != ""):
		return m.stripHeader(arg)
	case scriptPattern.MatchString(previous) && (quote != "" || !shell && strings.ContainsAny(arg, spaces)):
		return m.nested(arg)
	}

	m.program(arg)
	switch {
	case m.attached && isAttachedPassword(arg):
		return "-p" + maskedSecret
	case m.tool == "curl" && isAttachedUser(arg):
		return "-u" + m.userPassword(arg[2:])
	case arg != "" && (arg == m.flag || secretFlag(arg) || slices.Contains(userFlags, arg) || slices.Contains(headerFlags, arg) || scriptPattern.MatchString(arg)):
		m.pending = arg
		return arg
	}
	return m.stripArg(arg, shell, quote != "")
}

// program notes the program that the arguments after it are for. curl runs none:
// what is named like one is a file that it writes.
func (m *commandMask) program(arg string) {
	if m.tool == "curl" || strings.Contains(arg, "://") {
		return
	}
	tool, _, _ := strings.Cut(path.Base(arg), ":") // an image has a tag
	if flag, attached := passwordFlag(tool); flag != "" || tool == "curl" || slices.Contains(containerTools, tool) {
		m.tool, m.flag, m.attached = tool, flag, attached
	}
}

func (m commandMask) stripArg(arg string, shell, quoted bool) string {
	if header, ok := strings.CutPrefix(arg, "-H"); ok && header != "" && !strings.HasPrefix(header, "=") && (!shell || quoted || enclosed(header)) {
		return "-H" + m.stripHeader(header)
	}
	name, value, ok := strings.Cut(arg, "=")
	switch {
	case !ok || strings.ContainsAny(name, " \t\n?"):
	case slices.Contains(headerFlags, name) && (!shell || quoted || enclosed(value)):
		return name + "=" + m.stripHeader(value)
	case slices.Contains(userFlags, name):
		return name + "=" + m.userPassword(value)
	case shell && isAuthorization(name) && schemePattern.MatchString(value+" "):
		// The secret is the next word: stripAssignments masks it.
	case secretAssignment(name):
		if shell && !quoted {
			return name + "=" + maskValue(value)
		}
		return name + "=" + maskedSecret
	}
	if !shell {
		return StripSecretsFromCommand(arg)
	}
	if quoted {
		return m.nested(arg)
	}
	return m.stripQuoted(arg)
}

// stripQuoted masks the command lines between the quotes within an argument. In a
// line of ps, which shows no quotes, these are what is between two apostrophes.
func (m commandMask) stripQuoted(arg string) string {
	var out strings.Builder
	done := 0
	for i := 0; i < len(arg); i++ {
		end := closingQuote(arg[i:])
		switch {
		case arg[i] == '\\':
			i++
			continue
		case end < 0:
			continue
		}
		if inner, quote := unquote(arg[i : i+end+1]); strings.ContainsAny(inner, spaces) {
			if masked := m.nested(inner); masked != inner {
				out.WriteString(arg[done:i] + requote(masked, quote))
				done = i + end + 1
			}
		}
		i += end
	}
	return out.String() + arg[done:]
}

func (m commandMask) stripHeader(header string) string {
	if enclosed(header) {
		return header[:1] + m.stripHeader(header[1:len(header)-1]) + header[:1]
	}
	if name, _, ok := strings.Cut(header, ":"); ok && secretName(strings.TrimSpace(name), true) {
		return name + ": " + maskedSecret
	}
	return m.nested(header)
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
	if !ok || slices.Contains(containerTools, m.tool) || m.tool != "curl" && strings.Contains(value, "://") {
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
		if secretAssignment(name) || strings.EqualFold(name, "pwd") && !isFolder(before, rest) {
			inURL := strings.Contains(before[strings.LastIndexAny(before, " \t\n")+1:], "?")
			kept, value := assignedValue(name, rest, inURL)
			out.WriteString(kept + maskValue(value))
			rest = rest[len(kept)+len(value):]
		}
		text = rest
	}
}

// isFolder reports the value of a PWD that is the shell's folder, and not the
// password of a connection string, whose fields a ; separates.
func isFolder(before, value string) bool {
	word, _, _ := strings.Cut(value, " ")
	return strings.HasPrefix(value, "/") && !strings.HasSuffix(before, ";") && !strings.Contains(strings.TrimRight(word, ";"), ";")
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

// isAuthorization reports the name of a header whose value starts with a scheme.
func isAuthorization(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), "authorization")
}

// alreadyMasked reports a value that was masked within its quotes, which may be
// escaped, or that ends with those of the text around it.
func alreadyMasked(s string) bool {
	rest, ok := strings.CutPrefix(strings.TrimLeft(s, `\"'`), maskedSecret)
	return ok && rest != "" && strings.IndexByte(`\"'`, rest[0]) >= 0
}

// assignedValue is the value of name that rest starts with, and the scheme
// before it, which is no secret.
func assignedValue(name, rest string, inURL bool) (scheme, value string) {
	if strings.HasSuffix(strings.ToLower(name), "cookie") && !strings.HasPrefix(rest, "\"") && !strings.HasPrefix(rest, "'") {
		return "", cookiesPattern.FindString(rest)
	}
	if isAuthorization(name) && !strings.HasPrefix(rest, `"`) && !strings.HasPrefix(rest, "'") {
		scheme = schemePattern.FindString(rest)
	}
	value = rest[len(scheme):]
	if alreadyMasked(value) {
		return scheme, ""
	}
	stops := spaces
	if inURL {
		stops += "&"
	}
	if strings.HasPrefix(value, "\"") || strings.HasPrefix(value, "'") {
		stops += ",}]"
	}
	if opensQuote(value) {
		return scheme, value
	}
	return scheme, value[:scanWord(value, stops).end]
}

// opens reports that the secret in the word that line starts with is in a quote
// that nothing closes.
func (m commandMask) opens(line, word string) bool {
	name, _, assigned := strings.Cut(word, "=")
	switch {
	case m.pending != "" && !scriptPattern.MatchString(m.pending):
		return opensQuote(line)
	case m.attached && isAttachedPassword(word), m.tool == "curl" && isAttachedUser(word):
		return opensQuote(line[2:])
	case assigned && (secretAssignment(name) || slices.Contains(userFlags, name) || slices.Contains(headerFlags, name)):
		return opensQuote(line[len(name)+1:])
	}
	return false
}

func (m commandMask) stripFlags(line string) string {
	var out strings.Builder
	for len(line) > 0 {
		if n := max(separator(line), len(line)-len(strings.TrimLeft(line, spaces))); n > 0 {
			if strings.ContainsAny(line[:n], "|;&\n") {
				m = commandMask{depth: m.depth}
			}
			out.WriteString(line[:n])
			line = line[n:]
			continue
		}
		found := scanWord(line, spaces)
		if m.opens(line, line[:found.end]) {
			found = word{end: len(line)}
		}
		out.WriteString(m.argument(line[:found.end], true))
		if found.after > 0 {
			m = commandMask{depth: m.depth}
			m.program(line[found.after:found.end])
		}
		line = line[found.end:]
	}
	return out.String()
}
