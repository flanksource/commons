package logger

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// keyBlock is the name of a PEM block, apart from its marks so that scanners do not take a test for a key.
const keyBlock = "PRIVATE KEY"

var _ = Describe("the secrets of a command line", func() {
	const secret, login = "hunter2", "me:hunter2"
	DescribeTable("are masked", func(command, want string) {
		Expect(StripSecretsFromCommand(command)).To(Equal(want))
		Expect(StripSecretsFromCommand(want)).To(Equal(want), "masked again")
	},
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

var _ = DescribeTable("secrets in any text", func(text, want string) {
	Expect(StripSecrets(text)).To(Equal(want))
},
	Entry("the password of a URL", "dial postgres://me:hunter2@db:5432/app: refused", "dial postgres://me:****@db:5432/app: refused"),
	Entry("the user of a URL stays", "fetch https://me@example.com/a failed", "fetch https://me@example.com/a failed"),
	Entry("a token", "cloned with ghp_0123456789abcdefghij from 10.0.0.1:443", "cloned with **** from 10.0.0.1:443"),
	Entry("a private key", "key:\n-----BEGIN "+keyBlock+"-----\nMIIabc\n-----END "+keyBlock+"-----\nend", "key:\n****\nend"),
	Entry("a flag", `ran "login --password 'two words' --port 1"`, `ran "login --password **** --port 1"`),
	Entry("a cookie in a JSON string", `{"h":"Cookie: a=hunter2; b=c","port":1}`, `{"h":"Cookie: ****","port":1}`),
	Entry("a key written as one word", "accessToken: hunter2", "accessToken: h****"),
	Entry("YAML", "image: acme/auth:v2\nauth: enabled\ntokens: 512\ntoken_file: /run/token\nwebhook: on", "image: acme/auth:v2\nauth: enabled\ntokens: 512\ntoken_file: /run/token\nwebhook: on"),
	Entry("a page cursor", `{"next":"eyJpZCI6MTIzNDU2Nzg5MH0"}`, `{"next":"eyJpZCI6MTIzNDU2Nzg5MH0"}`),
)
