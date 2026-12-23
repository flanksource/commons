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
