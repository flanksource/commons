package har_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/flanksource/commons/har"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("HAR capture of credential paths", func() {
	const (
		fakeSecret = "FAKE-SECRET-0123456789-NOT-A-REAL-CREDENTIAL"
		body       = `{"data":{"tls.crt":"` + fakeSecret + `"}}`
	)

	DescribeTable("records bodies unless the path serves credentials", func(path string, sensitive, recorded bool) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}))
		DeferCleanup(server.Close)
		config := har.DefaultConfig()
		config.CaptureSensitive = sensitive
		collector := har.NewCollector(config)

		client := &http.Client{Transport: collector.Middleware()(http.DefaultTransport)}
		resp, err := client.Post(server.URL+path, "application/json", strings.NewReader(body))
		Expect(err).ToNot(HaveOccurred())
		received, err := io.ReadAll(resp.Body)
		Expect(err).ToNot(HaveOccurred())
		Expect(resp.Body.Close()).To(Succeed())
		Expect(string(received)).To(Equal(body), "the caller must still receive the original response")

		Expect(collector.Entries()).To(HaveLen(1))
		entries, err := json.Marshal(collector.Entries())
		Expect(err).ToNot(HaveOccurred())
		Expect(string(entries)).To(ContainSubstring(path))
		Expect(strings.Contains(string(entries), fakeSecret)).To(Equal(recorded))
	},
		Entry("a secret", "/api/v1/namespaces/default/secrets/example", false, false),
		Entry("a config map", "/api/v1/namespaces/default/configmaps/example", false, true),
		Entry("a secret, when sensitive capture is on", "/api/v1/namespaces/default/secrets/example", true, true),
	)
})
