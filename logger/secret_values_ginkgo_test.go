package logger

import (
	"encoding/base64"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("the secrets of an environment", func() {
	It("are the values of variables named like a credential", func() {
		for _, name := range []string{
			"API_TOKEN", "github_token", "AWS_SECRET_ACCESS_KEY", "AWS_ACCESS_KEY_ID", "PGPASSWORD", "GPG_PASSPHRASE", "SIGNING_KEY", "SSH_KEY_BASE64",
			"DEPLOY_KEY_2", "NPM_AUTH", "npm_config__auth", "DOCKER_AUTH_CONFIG", "MYSQL_PWD", "REDIS_PASS", "SSHPASS", "GH_PAT", "REGISTRY_CREDS",
			"SENTRY_DSN", "TOKEN2", "API_TOKENS", "clientSecret", "AUTH", "DSN", "AZURE_CONNECTION_STRING", "SLACK_WEBHOOK_URL", "SESSION_COOKIE", "CI_JWT",
		} {
			Expect(SecretsFromEnvironment([]string{name + "=k7Wq9xTz"})).To(Equal([]string{"k7Wq9xTz"}), name)
			Expect(StripSecretsFromCommand("env " + name + "=k7Wq9xTz make")).To(Equal("env " + name + "=**** make"))
		}
		for _, name := range []string{
			"PATH", "PWD", "OLDPWD", "KEYBOARD", "GOFLAGS", "SSH_AUTH_SOCK", "XAUTHORITY", "BYPASS", "AUTHOR", "GIT_AUTHOR_NAME", "PATTERN", "COMPASS",
			"MONKEY", "PUBLIC_KEY", "CACHE_KEY", "MAX_TOKENS", "LLM_MAX_OUTPUT_TOKENS", "TOKENIZERS_PARALLELISM", "DATABASE_URL", "PASSED", "USERNAME", "PASSWORD_FILE", "SSH_KEY_PATH", "INPUT_TOKENS",
		} {
			Expect(SecretsFromEnvironment([]string{name + "=k7Wq9xTz"})).To(BeEmpty(), name)
		}
	})

	DescribeTable("include a URL with a password, whatever its variable, and the password", func(url string, secrets ...string) {
		Expect(SecretsFromEnvironment([]string{"DATABASE_URL=" + url})).To(Equal(append([]string{url}, secrets...)))
	},
		Entry("plain", "postgres://app:k7Wq9xTz@db/app", "k7Wq9xTz"),
		Entry("escaped", "postgres://app:k7%40Wq9@db/app", "k7%40Wq9", "k7@Wq9"),
		Entry("with an @ as it is", "redis://:k7@Wq9@cache:6379", "k7@Wq9"),
		Entry("with an invalid escape", "mysql://app:k7%zzWq9@db", "k7%zzWq9"),
		Entry("the same as the user, which is no secret", "postgres://gavel:gavel@db/app"),
	)

	It("leave out URLs without a password, and values that would garble the output", func() {
		Expect(SecretsFromEnvironment([]string{
			"A_URL=https://example.org:8443/a@b", "B_URL=ssh://git@example.org/x", "A_TOKEN=", "B_TOKEN=true", "C_TOKEN=1", "D_TOKEN=YES",
			"E_TOKEN=abc", "F_AUTH=none", "POSTGRES_PASSWORD=postgres", "G_TOKEN= ", "broken",
		})).To(Equal([]string{}))
	})

	It("come longest first and once, so that no part of one is left", func() {
		Expect(SecretsFromEnvironment([]string{"A_TOKEN=k7Wq", "B_TOKEN=k7Wq9xTz\n", "C_TOKEN=k7Wq"})).To(Equal([]string{"k7Wq9xTz", "k7Wq"}))
	})
})

func known(secrets ...string) func(string) string {
	forms := SecretForms(secrets...)
	return func(text string) string { return StripKnownSecrets(text, forms) }
}

var _ = Describe("known secrets", func() {
	It("are masked as ps prints them, and by line", func() {
		mask := known("two  spaces\tand é", "-----BEGIN KEY-----\nMIIabcdefgh\nshort\n", "ab", "abcdef", " ", "éé")
		for _, shown := range []string{"two spaces and é", "two spaces?and ??", "two spaces?and ?", "two spaces?and é", `two spaces\011and M-CM-)`, `two spaces\011and \303\251`} {
			Expect(mask("login "+shown+" now")).To(Equal("login **** now"), shown)
		}
		Expect(mask("key MIIxabcdefgh and M-CM-)M-CM-)")).To(Equal("key MIIx****gh and ****"))
		Expect(mask("key MIIabcdefgh")).To(Equal("key ****"))
		Expect(mask("nothing to hide??")).To(Equal("nothing to hide??"))
		Expect(mask("x abcdef y")).To(Equal("x **** y"), "the longest value wins")
	})
	It("are masked URL-encoded, and in Base64 wherever they start", func() {
		phrase := "s3cret/va+lue of the job"
		mask := known(phrase, "short+")
		for _, shown := range []string{"s3cret%2Fva%2Blue+of+the+job", "s3cret%2Fva+lue%20of%20the%20job", "s3cret%2fva%2blue+of+the+job"} {
			Expect(mask("curl https://example.com/?q=" + shown + "&x=1")).To(Equal("curl https://example.com/?q=****&x=1"))
		}
		for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawURLEncoding} {
			for _, before := range []string{"", "a", "ab", "user:"} {
				encoded := encoding.EncodeToString([]byte(before + phrase + "?>"))
				shown := mask("echo " + encoded)
				Expect(shown).To(MatchRegexp(`^echo [\w+/-]{0,8}\*{4}[\w+/=-]{0,8}$`), encoded)
			}
		}
		Expect(mask("curl short%2B")).To(Equal("curl ****"))
	})
	It("are masked as JSON writes them", func() {
		Expect(known("a\"b\\c<d")(`{"x":"a\"b\\c<d a\"b\\c\u003cd"}`)).To(Equal(`{"x":"**** ****"}`))
	})
	It("give no form for a blank one", func() {
		Expect(SecretForms("", " \n")).To(BeEmpty())
	})
})

var _ = DescribeTable("which keys are sensitive in a log", func(key string, want bool) {
	Expect(IsSensitiveLogKey(key)).To(Equal(want))
	if want {
		Expect(IsSensitiveKey(key)).To(BeTrue(), "a key of a body is matched at least as widely")
	}
},
	Entry(nil, "username", true), Entry(nil, "pwd", true), Entry(nil, "MYSQL_PWD", true), Entry(nil, "PGPASSWORD", true), Entry(nil, "accessToken", true),
	Entry(nil, "gpg_passphrase", true), Entry(nil, "Set-Cookie", true), Entry(nil, "npm_auth", true), Entry(nil, "azure_connection_string", true),
	Entry(nil, "auth", false), Entry(nil, "webhook", false), Entry(nil, "public_key", false), Entry(nil, "cache_key", false), Entry(nil, "token_file", false),
	Entry(nil, "keyword", false), Entry(nil, "bypass", false), Entry(nil, "monkey", false), Entry(nil, "cookie_count", false), Entry(nil, "max_tokens", false), Entry(nil, "token_type", false),
	Entry("a message", "invalid accessToken", false),
)
