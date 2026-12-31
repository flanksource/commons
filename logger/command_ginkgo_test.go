package logger

import (
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// keyBlock is the name of a PEM block, apart from its marks so that scanners do not take a test for a key.
const keyBlock = "PRIVATE KEY"

var _ = Describe("the secrets of a command line", func() {
	const secret, login = "hunter2", "me:hunter2"
	DescribeTable("mask the same values in commands and argument slices", func(command, want string) {
		Expect(StripSecretsFromArgs(strings.Fields(command))).To(Equal(strings.Fields(want)))
		Expect(StripSecretsFromCommand(command)).To(Equal(want))
	},
		Entry("wrapped client", "sudo /usr/bin/mysql -palpha db", "sudo /usr/bin/mysql -p**** db"),
		Entry("hyphen and missing value", "redis-cli -a -alpha ping -a", "redis-cli -a **** ping -a"),
		Entry("qualified names", "tool --db-pwd alpha --secret-base64 beta --api-tokens gamma --key-id id", "tool --db-pwd **** --secret-base64 **** --api-tokens **** --key-id id"),
		Entry("assigned names", "tool --db-pwd=alpha --secret-base64=beta --api-tokens=gamma --key-id=id", "tool --db-pwd=**** --secret-base64=**** --api-tokens=**** --key-id=id"),
		Entry("curl credentials", "sudo curl --user bob:a://b -u 123:456 --user=1:2 -u3:4", "sudo curl --user bob:**** -u 123:**** --user=1:**** -u3:****"),
	)
	DescribeTable("are masked", func(command, want string) {
		Expect(StripSecretsFromCommand(command)).To(Equal(want))
		Expect(StripSecretsFromCommand(want)).To(Equal(want), "masked again")
	},
		Entry("escaped and joined", `TOKEN="one\"two three" tool --password 'one'two --token one\ two end`, `TOKEN="****" tool --password '****' --token **** end`),
		Entry("quoted arguments", `curl -u "me:alpha beta" -H 'X-Api-Key: alpha beta' x | mysql "-palpha beta" db`, `curl -u "me:****" -H 'X-Api-Key: ****' x | mysql "-p****" db`),
		Entry("attached quoted header", `curl -H'X-Api-Key: alpha beta' --header="Authorization: alpha beta" x`, `curl -H'X-Api-Key: ****' --header="Authorization: ****" x`),
		Entry("commands with a space between", `mysql -pfoo && redis-cli -a -bar | ssh -p22 host; mysql -pfoo; ssh -p22 host`, `mysql -p**** && redis-cli -a **** | ssh -p22 host; mysql -p****; ssh -p22 host`),
		Entry("separators", `mysql -p'one;two' -pa\|b -p"c&&d"; ssh -p22 x`, `mysql -p**** -p**** -p****; ssh -p22 x`),
		Entry("password in a URL", "psql postgres://me:hunter2@db:5432/app?sslmode=on", "psql postgres://me:****@db:5432/app?sslmode=on"),
		Entry("password in a URL that holds @", "psql postgres://me:hun@hunter2@db/app", "psql postgres://me:****@db/app"),
		Entry("credentials of a web URL", "git clone https://hunter2:x-oauth-basic@example.com/a.git", "git clone https://****@example.com/a.git"),
		Entry("password in a URL whose user holds @", "curl https://me@corp.example:"+secret+"@example.com/a", "curl https://****@example.com/a"),
		Entry("query of a URL", "curl https://example.com/?token=hunter2&page=2", "curl https://example.com/?token=****&page=2"),
		Entry("-u", "curl -s -u "+login+" https://example.com", "curl -s -u me:**** https://example.com"),
		Entry("-u without a user", "curl -u :hunter2 x", "curl -u :**** x"),
		Entry("-u attached", "curl -u"+login+" x", "curl -ume:**** x"),
		Entry("--user=", "curl --user="+login+" x", "curl --user=me:**** x"),
		Entry("-p of mysql", "/usr/bin/mysqldump -h db -phunter2 app", "/usr/bin/mysqldump -h db -p**** app"),
		Entry("-p of mysql in a shell", "sh -c mysql -phunter2 | ssh -p22 host", "sh -c mysql -p**** | ssh -p22 host"),
		Entry("-a of redis", "redis-cli -a hunter2 ping", "redis-cli -a **** ping"),
		Entry("flag with a space", "tool --npm-token hunter2 --db-password hunter2 run", "tool --npm-token **** --db-password **** run"),
		Entry("flag with =", "tool --client-secret=hunter2,x --signing-key=hunter2 run", "tool --client-secret=**** --signing-key=**** run"),
		Entry("flag with one dash", "tool -token hunter2 run", "tool -token **** run"),
		Entry("quoted value", `sh -c "login --password 'hunter2 and more' now"`, `sh -c "login --password '****' now"`),
		Entry("assignments", "env NPM_TOKEN=hunter2 PGPASSWORD=hunter2 MYSQL_PWD=hunter2 AWS_SECRET_ACCESS_KEY=hunter2 make all", "env NPM_TOKEN=**** PGPASSWORD=**** MYSQL_PWD=**** AWS_SECRET_ACCESS_KEY=**** make all"),
		Entry("assignment within a flag", "docker run -e API_KEY=hunter2 --env=TOKEN=hunter2 img", "docker run -e API_KEY=**** --env=TOKEN=**** img"),
		Entry("property", "java -Dspring.datasource.password=hunter2 -jar app.jar", "java -Dspring.datasource.password=**** -jar app.jar"),
		Entry("header", "curl -H Authorization: Bearer hunter2 -H X-Api-Key: hunter2 -H Accept: text/html x", "curl -H Authorization: Bearer **** -H X-Api-Key: **** -H Accept: text/html x"),
		Entry("header without a space", "curl -HX-Api-Key:hunter2 x", "curl -HX-Api-Key: **** x"),
		Entry("cookies", "curl -H Cookie: a=hunter2; b=hunter2 https://example.com", "curl -H Cookie: **** https://example.com"),
		Entry("JSON", `curl -d {"user":"me","password":"hunter2 x"} x`, `curl -d {"user":"me","password":"****"} x`),
		Entry("GitHub", "tool ghp_0123456789abcdefghij x_github_pat_0123456789abc", "tool **** x_****"),
		Entry("GitLab, AWS, Slack", "tool glpat-0123456789abcdef AKIA0123456789ABCDEF xoxb-0123456789-abc", "tool **** **** ****"),
		Entry("sk- and JWT", "tool sk-proj-0123456789abcdefgh /tmp/eyJhbGciOiJI.eyJzdWIiOiIx.c2ln", "tool **** /tmp/****"),
		Entry("private key", "tool --cert x -----BEGIN RSA "+keyBlock+"-----?MIIhunter2?-----END RSA "+keyBlock+"----- y", "tool --cert x **** y"),
	)
	DescribeTable("leave the rest readable", func(command string) {
		Expect(StripSecretsFromCommand(command)).To(Equal(command))
	},
		Entry(nil, "go test -race -run TestTokenBucket ./pkg/token/... ./internal/secret"),
		Entry(nil, "go build -ldflags -X main.version=1.2.3 -o /tmp/key ./cmd/passwd"),
		Entry(nil, "node /srv/node_modules/.bin/vitest run src/password.test.ts --reporter=json"),
		Entry(nil, "ssh -p 22 -i /home/me/.ssh/id_ed25519 -o StrictHostKeyChecking=no git@github.com"),
		Entry(nil, "git clone ssh://git@github.com/acme/tokenizer.git"),
		Entry(nil, "git push -u origin feat/api-token"),
		Entry(nil, "docker run -p 8080:80 -p8443:443 -u 1000:1000 -v /a:/b acme/auth:v2"),
		Entry(nil, "docker login --username me --password-stdin ghcr.io"),
		Entry(nil, "psql --no-password -p 5432 -U me -d app"),
		Entry(nil, "npm publish --tag latest --access public --registry https://registry.npmjs.org/"),
		Entry(nil, "npx http://localhost:4873/@acme/cli@1.2.3 run"),
		Entry(nil, "make deploy ENV=staging MONKEY=1 TOKEN_FILE=/run/secrets/token PWD=/work"),
		Entry(nil, "python -m sk-learn-contrib-examples --max_tokens=100 --tokenizer=bpe"),
		Entry(nil, "gpg --public-key release --key-id 0123 --passphrase-file /run/p"),
		Entry(nil, "mkdir -p /work/pass/key/secret"),
		Entry(nil, "sudo -u postgres pg_dump app"),
		Entry(nil, "rustc --edition 2021 --crate-name disk_usage src/keyboard.rs"),
		Entry(nil, "sh -c 'echo done; exit 0' && true"),
		Entry(nil, "/work/my project/file (deleted).txt"),
	)
	It("may go on after a separator without a space, which hides the next program but not its secrets", func() {
		Expect(StripSecretsFromCommand(`mysql -pfoo&&redis-cli -a -bar|ssh -p22 host`)).To(Equal(`mysql -p**** -a **** -p22 host`))
	})
	It("are found in arguments too, each of which is masked whole", func() {
		args := []string{"tool", "--password", "two words", "-H", "Authorization: Bearer hunter2", "--header=Cookie: a=hunter2; b", "API_AUTH=two words", "--user=me:hunter2", "--header", "Accept: text/html", `{"password":"hunter2","port":"5432"}`, "--token"}
		Expect(StripSecretsFromArgs(args)).To(Equal([]string{"tool", "--password", "****", "-H", "Authorization: ****", "--header=Cookie: ****", "API_AUTH=****", "--user=me:****", "--header", "Accept: text/html", `{"password":"****","port":"5432"}`, "--token"}))
		Expect(args[2]).To(Equal("two words"))
		Expect(StripSecretsFromArgs(nil)).To(BeEmpty())
		Expect(StripSecretsFromArgs([]string{"psql", "-p", "5432"})).To(Equal([]string{"psql", "-p", "5432"}))
		Expect(StripSecretsFromArgs([]string{"mysqldump", "-p" + secret, "--db-password", secret, "-u", "me:" + secret, "API_AUTH=" + secret})).To(Equal(
			[]string{"mysqldump", "-p****", "--db-password", "****", "-u", "me:****", "API_AUTH=****"}))
		Expect(StripSecretsFromArgs([]string{"docker", "-u", "1000:1000", "-p8080:80"})).To(Equal([]string{"docker", "-u", "1000:1000", "-p8080:80"}))
	})
})

// phrase is a password of two words, the second of which is easily left behind.
const phrase = "alpha" + " beta"

// digits are a user and a password that could be the ids of both.
const digits = "123" + ":456"

var _ = DescribeTable("a secret is masked to its end", func(command, want string) {
	Expect(StripSecretsFromCommand(command)).To(Equal(want))
	Expect(StripSecretsFromCommand(want)).To(Equal(want), "masked again")
},
	Entry("escaped quotes in an assignment", `TOKEN="a\"`+phrase+`" make`, `TOKEN="****" make`),
	Entry("escaped quotes in a flag's value", `login --password "a\"`+phrase+`" now`, `login --password "****" now`),
	Entry("escaped space", `TOKEN=alpha\ beta make`, `TOKEN=**** make`),
	Entry("quoted and plain text together", `TOKEN='`+phrase+`'gamma make`, `TOKEN='****' make`),
	Entry("a token and more", "TOKEN=AKIA"+"0123456789ABCDEF/alpha make", "TOKEN=**** make"),
	Entry("quotes in a script", `sh -c "login --password \"`+phrase+`\" now"`, `sh -c "login --password \"****\" now"`),
	Entry("backslashes in a script stay", `sh -c "printf 'a\nb\\n' $x \$y; TOKEN=alpha make"`, `sh -c "printf 'a\nb\\n' $x \$y; TOKEN=**** make"`),
	Entry("quoted JSON", `curl -d '{"password": "`+phrase+`", "port": 1}' x`, `curl -d '{"password": "****", "port": 1}' x`),
	Entry("an assignment in quotes", `docker run -e "API_KEY=`+phrase+`" img`, `docker run -e "API_KEY=****" img`),
	Entry("a script that assigns", `sh -c 'API_KEY=alpha make all'`, `sh -c 'API_KEY=**** make all'`),
	Entry("quoted -u", `curl -u "me:`+phrase+`" x`, `curl -u "me:****" x`),
	Entry("quoted --user=", `curl --user='me:`+phrase+`' x`, `curl --user='me:****' x`),
	Entry("quoted -p", `mysql "-p`+phrase+`" db`, `mysql "-p****" db`),
	Entry("quoted header", `curl -H 'X-Api-Key: `+phrase+`' x`, `curl -H 'X-Api-Key: ****' x`),
	Entry("quoted cookies", `curl -H "Cookie: a=alpha; b=beta" x`, `curl -H "Cookie: ****" x`),
	Entry("a separator in quotes", `mysql -p'alpha;beta' db`, `mysql -p**** db`),
	Entry("a separator as ps shows it", `mysql -palpha;beta db`, `mysql -p**** db`),
	Entry("a program after a separator", `cd /x;mysql -palpha db`, `cd /x;mysql -p**** db`),
	Entry("a wrapped program", "sudo mysql -palpha db", "sudo mysql -p**** db"),
	Entry("a password that starts with a dash", "redis-cli -a -alpha ping", "redis-cli -a **** ping"),
	Entry("the flag -pwd", "tool --db-pwd alpha run", "tool --db-pwd **** run"),
	Entry("the flag of an encoded secret", "tool --secret-base64 alpha run", "tool --secret-base64 **** run"),
	Entry("the flag of several tokens", "tool --api-tokens alpha run", "tool --api-tokens **** run"),
	Entry("a user and password of digits", "curl -u "+digits+" x", "curl -u 123:**** x"),
	Entry("a file named like a program", "curl -o kubectl -u me:"+"alpha x", "curl -o kubectl -u me:**** x"),
	Entry("a connection string", "tool Server=db;Pwd=/alpha;User=me", "tool Server=db;Pwd=****"),
	Entry("Digest as ps shows it", `curl -H Authorization: Digest username="me", nonce="a:b", response="alpha" x`, `curl -H Authorization: Digest **** x`),
	Entry("a password with ://", "curl --user bob:a://b x", "curl --user bob:**** x"),
	Entry("apostrophes that quote nothing", "tool --note Bob's --password alpha --list it's", "tool --note Bob's --password **** --list it's"),
	Entry("an apostrophe alone", "mysql --note Bob's -palpha db", "mysql --note Bob's -p**** db"),
	Entry("a cut quote", `login --password "`+phrase, `login --password "****"`),
	Entry("a cut quote in an assignment", `TOKEN="`+phrase, `TOKEN="****"`),
	Entry("a scheme in an assignment", `X="Authorization=Bearer alpha" y`, `X="Authorization=Bearer ****" y`),
	Entry("a scheme in an assignment without quotes", `tool Authorization=Basic alpha y`, `tool Authorization=Basic **** y`),
	Entry("a kind of authentication", `tool --auth=basic --port 1`, `tool --auth=**** --port 1`),
	Entry("quotes within those of a script", `sh -c 'curl -H "Authorization: Bearer alpha" --password "`+phrase+`" x'`, `sh -c 'curl -H "Authorization: ****" --password "****" x'`),
	Entry("a cut quote after -p", `mysql -p"`+phrase, `mysql -p****`),
)

var _ = DescribeTable("each argument is masked to its end", func(args, want []string) {
	Expect(StripSecretsFromArgs(args)).To(Equal(want))
},
	Entry("a URL in a script", []string{"sh", "-c", "curl https://me:" + "alpha@example.com -HX-Api-Key:alpha"}, []string{"sh", "-c", "curl https://****@example.com -HX-Api-Key: ****"}),
	Entry("a token in a header", []string{"curl", "-H", "X-Debug: ghp_" + "0123456789abcdefghij"}, []string{"curl", "-H", "X-Debug: ****"}),
	Entry("a token and a label in a script", []string{"sh", "-c", "send Bearer alpha password => alpha"}, []string{"sh", "-c", "send Bearer **** password => ****"}),
	Entry("a file named like a program", []string{"curl", "-o", "kubectl", "-u", "me:" + "alpha", "x"}, []string{"curl", "-o", "kubectl", "-u", "me:****", "x"}),
	Entry("a wrapped program", []string{"sudo", "mysql", "-palpha", "db"}, []string{"sudo", "mysql", "-p****", "db"}),
	Entry("a user and password of digits", []string{"curl", "-u", digits, "--user", "bob:a://b"}, []string{"curl", "-u", "123:****", "--user", "bob:****"}),
	Entry("flags", []string{"tool", "--db-pwd", "alpha", "--secret-base64", "alpha", "--api-tokens", "-alpha"}, []string{"tool", "--db-pwd", "****", "--secret-base64", "****", "--api-tokens", "****"}),
	Entry("separators and spaces", []string{"mysql", "-palpha;" + phrase, "--password", phrase, "TOKEN=" + phrase}, []string{"mysql", "-p****", "--password", "****", "TOKEN=****"}),
	Entry("a script", []string{"sh", "-c", "TOKEN=alpha login --password '" + phrase + "' | tee out"}, []string{"sh", "-c", "TOKEN=**** login --password '****' | tee out"}),
	Entry("a dash", []string{"redis-cli", "-a", "-alpha", "ping"}, []string{"redis-cli", "-a", "****", "ping"}),
	Entry("ids of a container", []string{"sudo", "docker", "run", "-u", "1000:1000", "img", "--key-id", "7"}, []string{"sudo", "docker", "run", "-u", "1000:1000", "img", "--key-id", "7"}),
)

// best is the shortest of three runs of strip over line.
func best(strip func(string) string, line string) time.Duration {
	took := time.Hour
	for range 3 {
		started := time.Now()
		strip(line)
		took = min(took, time.Since(started))
	}
	return took
}

var _ = DescribeTable("masks a long line in linear time", func(strip func(string) string) {
	runs := func(n int) string { return "--password " + strings.Repeat(";", n) + "x" }
	Expect(best(strip, runs(128<<10))).To(BeNumerically("<", 80*best(strip, runs(8<<10))+5*time.Millisecond))
	for _, part := range []string{`'`, `"`, `\"`, `"'`, `\\"' `, `a="b' `, `TOKEN=`, `password: `, `https://a:`, `-p `, `mysql `, `; `, `x'y z' `, `[{"a":`, `password `, `password for a `, `Bearer `, `token => `} {
		short, long := strings.Repeat(part, (8<<10)/len(part)), strings.Repeat(part, (128<<10)/len(part))
		// Sixteen times as long: 256 times as slow if it were quadratic.
		Expect(best(strip, long)).To(BeNumerically("<", 80*best(strip, short)+5*time.Millisecond), "%q", part)
	}
},
	Entry("of a command", StripSecretsFromCommand),
	Entry("of any text", func(text string) string { return StripSecrets(text) }),
)

var _ = DescribeTable("secrets in any text", func(text, want string) {
	Expect(StripSecrets(text)).To(Equal(want))
},
	Entry("shared key rules", "message npm_auth=alpha MYSQL_PWD=beta AZURE_CONNECTION_STRING=gamma", "message npm_auth=a**** MYSQL_PWD=b**** AZURE_CONNECTION_STRING=g****"),
	Entry("escaped flag", `run --password "one\"two three" --secret one\ two end`, "run --password **** --secret **** end"),
	Entry("joined assignment", "message TOKEN='one'two end", "message TOKEN=**** end"),
	Entry("the password of a URL", "dial postgres://me:hunter2@db:5432/app: refused", "dial postgres://me:****@db:5432/app: refused"),
	Entry("the user of a URL stays", "fetch https://me@example.com/a failed", "fetch https://me@example.com/a failed"),
	Entry("a token", "cloned with ghp_0123456789abcdefghij from 10.0.0.1:443", "cloned with **** from 10.0.0.1:443"),
	Entry("a private key", "key:\n-----BEGIN "+keyBlock+"-----\nMIIabc\n-----END "+keyBlock+"-----\nend", "key:\n****\nend"),
	Entry("a flag", `ran "login --password 'two words' --port 1"`, `ran "login --password **** --port 1"`),
	Entry("a flag with escaped quotes", `ran login --password "a\"`+phrase+`" --port 1`, `ran login --password **** --port 1`),
	Entry("a value with escaped quotes", `set password="a\"`+phrase+`" port=1`, `set password="****a" port=1`),
	Entry("a key with escaped quotes", `password="a\"`+phrase+`", port=1`, `password="****a", port=1`),
	Entry("names of all kinds within a line", "message npm_auth=alpha MYSQL_PWD=alpha AZURE_CONNECTION_STRING=alpha", "message npm_auth=a**** MYSQL_PWD=a**** AZURE_CONNECTION_STRING=a****"),
	Entry("a pair within the value of another", "error: db: password=alpha url=token=alpha", "error: db: password=a**** url=token=a****"),
	Entry("a quote within a value", "set password=ab'cd-efgh port=1", "set password=**** port=1"),
	Entry("quoted text within a value", "message password=one'two three' end", "message password=**** end"),
	Entry("quoted text within a flag's value", "message --password one'two three' end", "message --password **** end"),
	Entry("a quote within a labelled value", "the password => ab'cd-efgh is set", "the password => **** is set"),
	Entry("a value at the end of quoted text", `ran 'login password=alpha' and "login token=alpha" twice`, `ran 'login password=a****' and "login token=a****" twice`),
	Entry("quotes within others", `ran 'send "Bearer alpha" "password=alpha" "token => alpha"' twice`, `ran 'send "Bearer a****" "password=a****" "token => a****"' twice`),
	Entry("an apostrophe within a JSON value", `{"m":"set password=ab'cd-efgh to it","port":1}`, `{"m":"set password=**** to it","port":1}`),
	Entry("a value after an apostrophe", "Bob's password=ab'cd-efgh end", "Bob's password=**** end"),
	Entry("a connection string", "connect Server=db;Pwd=/swordfish;User Id=bob", "connect Server=db;Pwd=/****;User Id=bob"),
	Entry("the start of a connection string", "connect Pwd=/swordfish;Server=db", "connect Pwd=/****;Server=db"),
	Entry("a Digest header in JSON", `received {"Authorization":"Digest username=\"bob\", realm=\"a\", nonce=\"b\", uri=\"/\", response=\"alpha-beta-gamma-delta\"","port":1}`, `received {"Authorization":"****,length=97","port":1}`),
	Entry("a Digest header", `Authorization: Digest username="bob", realm="a", response="alpha"`, `Authorization: Digest ****`),
	Entry("the shell's folder", "started pwd=/work auth=ok", "started pwd=/work auth=ok"),
	Entry("a pair in a JSON string", `{"m":"got token: hunter2","port":1}`, `{"m":"got token: h****","port":1}`),
	Entry("a cookie in a JSON string", `{"h":"Cookie: a=hunter2; b=c","port":1}`, `{"h":"Cookie: ****","port":1}`),
	Entry("a key written as one word", "accessToken: hunter2", "accessToken: h****"),
	Entry("YAML", "image: acme/auth:v2\nauth: enabled\ntokens: 512\ntoken_file: /run/token\nwebhook: on", "image: acme/auth:v2\nauth: enabled\ntokens: 512\ntoken_file: /run/token\nwebhook: on"),
	Entry("a page cursor", `{"next":"eyJpZCI6MTIzNDU2Nzg5MH0"}`, `{"next":"eyJpZCI6MTIzNDU2Nzg5MH0"}`),
)

var _ = DescribeTable("a secret that a text names", func(text, command, stripped string) {
	Expect(StripSecretsFromCommand(text)).To(Equal(command))
	Expect(StripSecretsFromCommand(command)).To(Equal(command), "masked again")
	Expect(StripSecrets(text)).To(Equal(stripped))
},
	Entry(nil, "password => hunter2", "password => ****", "password => h****"),
	Entry(nil, `{:password => "hunter two", :port => 1}`, `{:password => "****", :port => 1}`, `{:password => "h****", :port => 1}`),
	Entry(nil, "the access key = hunter2", "the access key = ****", "the access key = h****"),
	Entry(nil, "the password = swordfish", "the password = ****", "the password = s****"),
	Entry(nil, "your api key: hunter2", "your api key: ****", "your api key: h****"),
	Entry(nil, "Password for me: hunter2", "Password for me: ****", "Password for me: h****"),
	Entry(nil, "Password for user bob: swordfish", "Password for user bob: ****", "Password for user bob: s****"),
	Entry(nil, "Password for 'https://git.example.com': swordfish", "Password for 'https://git.example.com': ****", "Password for 'https://git.example.com': s****"),
	Entry(nil, "the secret is hunter2", "the secret is ****", "the secret is h****"),
	Entry(nil, "the token is 'hunter2'.", "the token is '****'.", "the token is 'h****'."),
	Entry(nil, "got password hunter2 back", "got password **** back", "got password h**** back"),
	Entry(nil, "secret pa$sword", "secret ****", "secret p****"),
	Entry(nil, "sent Bearer abc to it", "sent Bearer **** to it", "sent Bearer a**** to it"),
	Entry(nil, "> Authorization: Bearer abc", "> Authorization: Bearer ****", "> Authorization: Bearer a****"),
)

var _ = DescribeTable("a text that only speaks of secrets stays readable", func(text string) {
	Expect(StripSecretsFromCommand(text)).To(Equal(text))
	Expect(StripSecrets(text)).To(Equal(text))
},
	Entry(nil, "SyntaxError: unexpected token at 3"),
	Entry(nil, "Unexpected token '<', line 12"),
	Entry(nil, "secret not found"),
	Entry(nil, "token expired!"),
	Entry(nil, "key ring"),
	Entry(nil, `{"inputTokens":5,"outputTokens":12}`),
	Entry(nil, "the token is expired, the password is required"),
	Entry(nil, "token 3 of 12, token 128k, token v1.2.3 after 10ms"),
	Entry(nil, "a token for user2 was made"),
	Entry(nil, "secret key ed25519, token oauth2, password argon2id"),
	Entry(nil, "read the token /run/secrets/token1"),
	Entry(nil, "kubectl get secret db-creds-2 -n app"),
	Entry(nil, "the password of $USER1 and token $TOKEN2"),
	Entry(nil, "TestToken case12345 passed"),
	Entry(nil, "bearer token missing, Bearer authentication is required"),
	Entry(nil, `WWW-Authenticate: Bearer realm="acme"`),
	Entry(nil, `header.Set("X-Auth", "Bearer "+value(1)) and "token "+id`),
	Entry(nil, "mail the password me@example.com"),
	Entry(nil, "| basic / bearer / oauth | such as `Bearer ` with its space | bearer | x |"),
)

var _ = DescribeTable("code stays readable in a command", func(command string) {
	Expect(StripSecretsFromCommand(command)).To(Equal(command))
},
	Entry(nil, "node -e users.map(token => token.id)"),
	Entry(nil, "node -e keys.map(key => key + 1)"),
	Entry(nil, "for _, secret := range secrets { token := info{id} }"),
	Entry(nil, "undefined: token token_test.go:12, secret pkg.Type2"),
	Entry(nil, "x.go:3: token := parse(x), token = strings.Trim(y), token == nil"),
)
