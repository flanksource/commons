package logger

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/flanksource/commons/logger/httpretty"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("credentials in less obvious forms", func() {
	It("masks a JSON value whose key is escaped, keeping the key as sent", func() {
		output := dumpExchange(loggedExchange{
			path: "/", responseType: "application/json",
			response: `{"to\u006ben":"` + fakeSecretKey + `","na\u006de":"kept"}`,
		})
		Expect(output).ToNot(ContainSubstring(fakeSecretKey))
		Expect(output).To(And(ContainSubstring(`to\u006ben`), ContainSubstring("kept")))
	})

	It("masks the value of a JSON key that cannot be decoded", func() {
		Expect(redactJSONText(`{"to\xken":"` + fakeSecretKey + `"}`)).ToNot(ContainSubstring(fakeSecretKey))
	})

	It("masks a SAML assertion in plain text", func() {
		output := dumpExchange(loggedExchange{path: "/", responseType: "text/plain", response: "status=ok assertion=" + fakeSecretKey})
		Expect(output).ToNot(ContainSubstring(fakeSecretKey))
		Expect(output).To(ContainSubstring("status=ok"))
	})

	It("leaves ordinary log messages about assertions alone", func() {
		Expect(StripSecrets("assertion: expected 3 rows")).To(Equal("assertion: expected 3 rows"))
	})

	DescribeTable("masks credentials in a Location header", func(location string) {
		output := dumpExchange(loggedExchange{path: "/", responseType: "text/plain", response: "ok", location: location})
		Expect(output).ToNot(ContainSubstring(fakeSecretKey))
		Expect(output).To(And(ContainSubstring("callback"), ContainSubstring("page=2")))
	},
		Entry("absolute", "https://example.com/callback?page=2&token="+fakeSecretKey),
		Entry("absolute path", "/callback?page=2&token="+fakeSecretKey),
		Entry("relative path", "callback?page=2&token="+fakeSecretKey),
	)

	DescribeTable("masks a relative URL in any header", func(value, want string) {
		output := dumpExchange(loggedExchange{path: "/", response: "ok", headers: http.Header{"X-Forwarded-Uri": {value}}})
		Expect(output).ToNot(ContainSubstring(fakeSecretKey))
		Expect(output).To(ContainSubstring(want))
	},
		Entry("with a signature", "/callback?page=2&sig="+fakeSecretKey, "/callback?page=2&sig="),
		Entry("that does not parse", "/callback%zz?page=2&token="+fakeSecretKey, "/callback%zz?page=2&token="),
		Entry("that does not parse, with a signature", "/callback%zz?SIG="+fakeSecretKey+"&page=2", "/callback%zz?SIG=****&page=2"),
		Entry("without a credential", `"Not?A Brand";v="8"`, `"Not?A Brand";v="8"`),
	)

	DescribeTable("masks an assertion in HTTP text", func(text, want string) {
		Expect(redactHTTPText(text)).To(Equal(want))
	},
		Entry("standalone", "assertion="+fakeSecretKey, "assertion=****"),
		Entry("inline", "status=ok client_assertion="+fakeSecretKey+" page=2", "status=ok client_assertion=**** page=2"),
		Entry("URL query", "GET https://example.com/?assertion="+fakeSecretKey+"&page=2", "GET https://example.com/?assertion=****&page=2"),
	)

	DescribeTable("masks credentials in JSON array strings", func(body, want string) {
		Expect(redactJSONText(body)).To(Equal(want))
	},
		Entry("URL", `{"links":["https://example.com/?token=demo-secret", "kept"]}`, `{"links":["https://example.com/?token=%2A%2A%2A%2At", "kept"]}`),
		Entry("embedded JSON", `{"events":["{\"token\":\"demo-secret\",\"name\":\"kept\"}"]}`, `{"events":["{\"token\":\"****t\",\"name\":\"kept\"}"]}`),
		Entry("mixed element types", `{"links":[1,null,"https://example.com/?token=demo-secret"]}`, `{"links":[1,null,"https://example.com/?token=%2A%2A%2A%2At"]}`),
		Entry("top-level array", `["https://example.com/?token=demo-secret"]`, `["https://example.com/?token=%2A%2A%2A%2At"]`),
		Entry("truncated", `{"links":["kept","https://example.com/?token=demo-secret`, `{"links":["kept","https://example.com/?token=%2A%2A%2A%2At"`),
	)

	DescribeTable("masks credentials in XML", func(body, want string) {
		Expect(redactXMLText(body, 0)).To(Equal(want))
	},
		Entry("CDATA", `<SessionToken><![CDATA[demo-secret]]></SessionToken>`, `<SessionToken>****t</SessionToken>`),
		Entry("CDATA surrounded by text", "<SessionToken>\n a<![CDATA[demo<secret]]>b\n</SessionToken>", `<SessionToken>****b</SessionToken>`),
		Entry("truncated CDATA", `<SessionToken><![CDATA[demo-secret`, `<SessionToken>****t`),
		Entry("XML in the CDATA of another element", `<Result><![CDATA[<Token>demo-secret</Token><Name>kept</Name>]]></Result>`, `<Result><![CDATA[<Token>****t</Token><Name>kept</Name>]]></Result>`),
		Entry("harmless CDATA", `<Name><![CDATA[a < b]]></Name>`, `<Name><![CDATA[a < b]]></Name>`),
		Entry("text after a comment", `<Token>abc<!-- x -->demo-secret</Token>`, `<Token>a****et</Token>`),
		Entry("text after a processing instruction", `<Token>abc<?x y?>demo-secret</Token>`, `<Token>a****et</Token>`),
		Entry("only a comment", `<Token><!--demo-secret--></Token>`, `<Token>****t</Token>`),
		Entry("truncated comment", `<Token>abc<!--demo-secret`, `<Token>****t`),
		Entry("element in the comment of another element", `<Name>kept<!-- old <Token>demo-secret</Token> --></Name>`, `<Name>kept<!-- old <Token>****t</Token> --></Name>`),
		Entry("element in a conditional comment", `<head><!--[if IE]><Token>demo-secret</Token><![endif]--></head>`, `<head><!--[if IE]><Token>****t</Token><![endif]--></head>`),
		Entry("element after text in CDATA", `<Result><![CDATA[note <Token>demo-secret</Token>]]></Result>`, `<Result><![CDATA[note <Token>****t</Token>]]></Result>`),
		Entry("CDATA nested past the limit", strings.Repeat("<a><![CDATA[", 4096)+"demo-secret", strings.Repeat("<a><![CDATA[", maxXMLSectionDepth+1)+"****"),
		Entry("attribute", `<Credentials token="demo-secret" region='kept'>visible</Credentials>`, `<Credentials token="****t" region='kept'>v****</Credentials>`),
		Entry("attribute containing >", `<User token='demo>secret'>visible</User>`, `<User token="****t">visible</User>`),
		Entry("attribute of an empty element", `<User token="demo-secret"/>`, `<User token="****t"/>`),
		Entry("attribute holding a URL", `<Link href="https://example.com/?a=1&amp;token=demo-secret"/>`, `<Link href="https://example.com/?a=1&amp;token=%2A%2A%2A%2At"/>`),
		Entry("truncated attribute", `<User token="demo>secret`, `<User token="****t"`),
		Entry("attribute and text", `<Token key="demo-secret">demo-secret</Token>`, `<Token key="****t">****t</Token>`),
		Entry("stray quote in a tag", `<Token title=it's>demo-secret</Token>`, `<Token title=it's>****t</Token>`),
	)

	DescribeTable("masks credentials that a body filter reports", func(filter httpretty.BodyFilter) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "response body")
		}))
		DeferCleanup(server.Close)
		var output bytes.Buffer
		log := &httpretty.Logger{RequestBody: true, ResponseBody: true}
		log.SetOutput(&output)
		log.SetBodyFilter(filter)

		resp, err := (&http.Client{Transport: log.RoundTripper(http.DefaultTransport)}).Post(server.URL, "text/plain", strings.NewReader("request body"))
		Expect(err).ToNot(HaveOccurred())
		Expect(resp.Body.Close()).To(Succeed())
		Expect(output.String()).To(ContainSubstring("filter"))
		Expect(output.String()).ToNot(ContainSubstring(fakeSecretKey))
	},
		Entry("in an error", func(http.Header) (bool, error) { return false, errors.New("token=" + fakeSecretKey) }),
		Entry("in a panic", func(http.Header) (bool, error) { panic("token=" + fakeSecretKey) }),
	)
})
