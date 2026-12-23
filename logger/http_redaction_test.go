package logger

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/flanksource/commons/logger/httpretty"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const (
	fakeSessionToken = "FAKE-SESSION-TOKEN-0123456789-NOT-A-REAL-CREDENTIAL"
	fakeSecretKey    = "FAKE-SECRET-KEY-0123456789-NOT-A-REAL-CREDENTIAL"
	fakeSignature    = "FAKE-SIGNATURE-0123456789-NOT-A-REAL-CREDENTIAL"
)

type loggedExchange struct {
	method, path, contentType, body  string
	headers                          http.Header
	responseType, response, location string
	maxResponseBody                  int64
}

// dumpExchange sends a request through a bare httpretty.Logger, configured with
// no redaction options, and returns everything it logged.
func dumpExchange(e loggedExchange) string {
	var receivedBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		Expect(err).ToNot(HaveOccurred())
		receivedBody = string(body)
		w.Header().Set("Content-Type", e.responseType)
		if e.location != "" {
			w.Header().Set("Location", e.location)
		}
		_, err = io.WriteString(w, e.response)
		Expect(err).ToNot(HaveOccurred())
	}))
	defer server.Close()

	var output bytes.Buffer
	log := &httpretty.Logger{
		Time: true, TLS: true, Auth: true,
		RequestHeader: true, RequestBody: true, ResponseHeader: true, ResponseBody: true,
		Formatters:      []httpretty.Formatter{&httpretty.JSONFormatter{}},
		MaxResponseBody: e.maxResponseBody,
	}
	log.SetOutput(&output)

	method := e.method
	if method == "" {
		method = http.MethodPost
	}
	req, err := http.NewRequest(method, server.URL+e.path, strings.NewReader(e.body))
	Expect(err).ToNot(HaveOccurred())
	req.Header = e.headers.Clone()
	if req.Header == nil {
		req.Header = http.Header{}
	}
	if e.contentType != "" {
		req.Header.Set("Content-Type", e.contentType)
	}
	resp, err := (&http.Client{Transport: log.RoundTripper(http.DefaultTransport)}).Do(req)
	Expect(err).ToNot(HaveOccurred())
	defer resp.Body.Close()
	received, err := io.ReadAll(resp.Body)
	Expect(err).ToNot(HaveOccurred())

	Expect(string(received)).To(Equal(e.response), "the caller must still receive the original response")
	Expect(receivedBody).To(Equal(e.body), "the server must still receive the original request")
	return output.String()
}

func expectNoFakeCredentials(output string) {
	GinkgoHelper()
	Expect(output).To(And(
		Not(ContainSubstring(fakeSessionToken)),
		Not(ContainSubstring(fakeSecretKey)),
		Not(ContainSubstring(fakeSignature)),
		Not(ContainSubstring("NOT-A-REAL")),
	))
}

var _ = Describe("HTTP log redaction", func() {
	It("redacts credential headers in any case and keeps the rest", func() {
		output := dumpExchange(loggedExchange{headers: http.Header{
			"X-Amz-Target":         {"CloudTrail_20131101.LookupEvents"},
			"x-amz-SECURITY-token": {fakeSessionToken},
			"Authorization":        {"AWS4-HMAC-SHA256 Credential=FAKE, Signature=" + fakeSignature},
			"Cookie":               {"session=" + fakeSessionToken},
			"X-Api-Key":            {fakeSecretKey + " with spaces"},
		}, response: "ok"})

		expectNoFakeCredentials(output)
		Expect(output).To(And(ContainSubstring("CloudTrail_20131101.LookupEvents"), ContainSubstring("200 OK")))
	})

	It("redacts presigned URL parameters in the request line and URL-valued headers", func() {
		presigned := "/bucket/object?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=" + fakeSecretKey +
			"&X-Amz-Security-Token=" + fakeSessionToken + "&x-amz-signature=" + fakeSignature + "&sig=" + fakeSignature
		output := dumpExchange(loggedExchange{method: http.MethodGet, path: presigned,
			response: "ok", location: "https://example.com" + presigned})

		expectNoFakeCredentials(output)
		Expect(strings.Count(output, "/bucket/object?X-Amz-Algorithm=AWS4-HMAC-SHA256&")).To(Equal(2))
	})

	DescribeTable("redacts credentials in bodies", func(e loggedExchange, kept string) {
		output := dumpExchange(e)
		expectNoFakeCredentials(output)
		Expect(output).To(ContainSubstring(kept))
	},
		Entry("STS XML response", loggedExchange{
			contentType:  "application/x-www-form-urlencoded; charset=utf-8",
			body:         "Action=AssumeRoleWithWebIdentity&WebIdentityToken=" + fakeSessionToken,
			responseType: "text/xml",
			response: "<AssumeRoleResponse><Credentials><SessionToken>" + fakeSessionToken + "</SessionToken><SecretAccessKey>" +
				fakeSecretKey + "</SecretAccessKey></Credentials><Arn>arn:example</Arn></AssumeRoleResponse>",
		}, "arn:example"),
		Entry("form request", loggedExchange{
			contentType: "application/x-www-form-urlencoded",
			body:        "Action=AssumeRoleWithSAML&SAMLAssertion=" + fakeSessionToken,
			response:    "ok",
		}, "Action=AssumeRoleWithSAML"),
		Entry("camel-case JSON response", loggedExchange{
			responseType: "application/x-amz-json-1.1",
			response:     `{"Name":"visible","SecretString":"a\"` + fakeSecretKey + `","accessTokens":["` + fakeSessionToken + `"]}`,
		}, "visible"),
		Entry("JSON embedded in a JSON string, as CloudTrail returns events", loggedExchange{
			responseType: "application/x-amz-json-1.1",
			response: `{"Events":[{"EventName":"AssumeRole","CloudTrailEvent":"{\"region\":\"visible\",\"credentials\":{\"sessionToken\":\"` +
				fakeSessionToken + `\"}}"}]}`,
		}, "visible"),
		Entry("JSON response truncated inside a secret", loggedExchange{
			responseType:    "application/x-amz-json-1.1",
			response:        `{"Name":"visible","Credentials":{"SessionToken":"` + fakeSessionToken + `"}}`,
			maxResponseBody: 90,
		}, "visible"),
		Entry("embedded JSON truncated inside a secret", loggedExchange{
			responseType:    "application/x-amz-json-1.1",
			response:        `{"Name":"visible","CloudTrailEvent":"{\"sessionToken\":\"` + fakeSessionToken + `\"}"}`,
			maxResponseBody: 100,
		}, "visible"),
	)
})
