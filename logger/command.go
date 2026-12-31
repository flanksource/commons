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
	quotedPattern     = regexp.MustCompile(`^(?:"[^"]*"|'[^']*')`)
	cookiesPattern    = regexp.MustCompile(`^[^\s"';]+(?:;\s*[^\s"';]+)*`)
	schemePattern     = regexp.MustCompile(`(?i)^["']?(?:basic|bearer|digest|negotiate|token|apikey)\s+`)
	bearerPattern     = regexp.MustCompile(`(?i)\b(bearer\s+)[^\s"']{8,}`)
	// joinedHeaderPattern is a header whose value follows it at once.
	joinedHeaderPattern = regexp.MustCompile(`((?:-H|--header)[= ]?["']?)([\w-]+):([^\s"']+)`)
	wordPattern         = regexp.MustCompile(`\S+`)
	flagPattern         = regexp.MustCompile(`^--?[A-Za-z]`)
	idsPattern          = regexp.MustCompile(`^\d*:\d*$`)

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
	return stripFlags(stripAssignments(line))
}

// StripSecretsFromArgs is a copy of args, which may start with the program's
// name, with the secrets removed that StripSecretsFromCommand removes. It knows
// where each argument ends.
func StripSecretsFromArgs(args []string) []string {
	stripped := slices.Clone(args)
	if len(args) == 0 {
		return stripped
	}
	flag, attached := passwordFlag(args[0])
	curl := path.Base(args[0]) == "curl"
	for i := 0; i < len(args); i++ {
		arg, last := args[i], i+1 == len(args)
		switch {
		case attached && isAttachedPassword(arg):
			stripped[i] = "-p" + maskedSecret
		case curl && isAttachedUser(arg):
			stripped[i] = "-u" + stripUserPassword(arg[2:])
		case last || flagPattern.MatchString(args[i+1]) && !secretFlag(arg) && arg != flag:
			stripped[i] = stripArg(arg)
		case secretFlag(arg), arg == flag:
			i++
			stripped[i] = maskedSecret
		case slices.Contains(userFlags, arg):
			i++
			stripped[i] = stripUserPassword(stripURLPasswords(args[i], true))
		case slices.Contains(headerFlags, arg):
			i++
			stripped[i] = stripHeader(args[i])
		default:
			stripped[i] = stripArg(arg)
		}
	}
	return stripped
}

func stripArg(arg string) string {
	name, value, ok := strings.Cut(arg, "=")
	switch {
	case !ok || strings.ContainsAny(name, " \t\n?"):
	case slices.Contains(headerFlags, name):
		return name + "=" + stripHeader(value)
	case slices.Contains(userFlags, name):
		return name + "=" + stripUserPassword(value)
	case secretName(name, true):
		return name + "=" + maskedSecret
	}
	return StripSecretsFromCommand(arg)
}

func stripHeader(header string) string {
	if name, _, ok := strings.Cut(header, ":"); ok && secretName(strings.TrimSpace(name), true) {
		return name + ": " + maskedSecret
	}
	return StripSecretsFromCommand(header)
}

// secretFlag reports a flag whose next argument is a secret.
func secretFlag(word string) bool {
	if !flagPattern.MatchString(word) || strings.Contains(word, "=") || strings.HasPrefix(word, "--no-") || !secretName(word, true) {
		return false
	}
	words := nameWords(strings.ToLower(word))
	last := len(words) - 1
	// Not --key-id, whose last word names no secret.
	return secretName(words[last], true) || last > 0 && words[last-1] == "connection"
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

// stripUserPassword is user:password without the password, or value when it has
// none, such as a uid:gid.
func stripUserPassword(value string) string {
	user, _, ok := strings.Cut(value, ":")
	if !ok || strings.Contains(value, "://") || idsPattern.MatchString(value) {
		return value
	}
	return user + ":" + maskedSecret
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
		if secretName(name, true) || strings.EqualFold(name, "pwd") && !strings.HasPrefix(rest, "/") {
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
	case quotedPattern.MatchString(value):
		return value[:1] + maskedSecret + value[:1]
	}
	return maskedSecret
}

// assignedValue is the value of name that rest starts with, and the scheme
// before it, which is no secret.
func assignedValue(name, rest string, inURL bool) (scheme, value string) {
	if quoted := quotedPattern.FindString(rest); quoted != "" {
		return "", quoted
	}
	if strings.HasPrefix(rest, maskedSecret) {
		return "", maskedSecret
	}
	if strings.HasSuffix(strings.ToLower(name), "cookie") {
		return "", cookiesPattern.FindString(rest)
	}
	scheme = schemePattern.FindString(rest)
	value = rest[len(scheme):]
	stops := " \t\r\n"
	if inURL {
		stops += "&"
	}
	if end := strings.IndexAny(value, stops); end >= 0 {
		value = value[:end]
	}
	return scheme, value
}

func stripFlags(line string) string {
	var out strings.Builder
	words := wordPattern.FindAllStringIndex(line, -1)
	word := func(index int) string {
		if index >= len(words) {
			return ""
		}
		return strings.Trim(line[words[index][0]:words[index][1]], `"'()`)
	}
	done, flag, attached, curl := 0, "", false, false
	mask := func(from, to int, with string) {
		out.WriteString(line[done:from] + with)
		done = to
	}
	for index, at := range words {
		if at[0] < done {
			continue
		}
		current, next := word(index), word(index+1)
		if short, joined := passwordFlag(current); short != "" {
			flag, attached = short, joined
		}
		curl = curl || path.Base(current) == "curl"
		name, value, assigned := strings.Cut(current, "=")
		switch {
		case strings.ContainsAny(current, "|;") || current == "&&":
			flag, attached, curl = "", false, false
		case curl && isAttachedUser(current):
			mask(at[0], at[1], "-u"+stripUserPassword(current[2:]))
		case attached && isAttachedPassword(current):
			mask(at[0], at[1], "-p"+maskedSecret)
		case assigned && slices.Contains(userFlags, name):
			if user := stripUserPassword(value); user != value {
				mask(at[0], at[1], name+"="+user)
			}
		case next == "":
		case slices.Contains(userFlags, current):
			if user := stripUserPassword(next); user != next {
				mask(words[index+1][0], words[index+1][1], user)
			}
		case current == flag, secretFlag(current):
			if from := words[index+1]; !flagPattern.MatchString(next) {
				value := line[from[0]:from[1]]
				if quoted := quotedPattern.FindString(line[from[0]:]); quoted != "" {
					value = quoted
				}
				mask(from[0], from[0]+len(value), maskValue(value))
			}
		}
	}
	return out.String() + line[done:]
}
