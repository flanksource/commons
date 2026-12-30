package http_test

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	commonshttp "github.com/flanksource/commons/http"
	"github.com/flanksource/commons/http/middlewares"
)

var _ = Describe("observing every client's requests", func() {
	It("sees each hop of clients built before and after it, until it is released", func() {
		server := httptest.NewTLSServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			if r.URL.Path == "/moved" {
				stdhttp.Redirect(w, r, "/here", stdhttp.StatusFound)
			}
		}))
		DeferCleanup(server.Close)
		get := func(client *commonshttp.Client, path string) {
			response, err := client.R(context.Background()).Get(server.URL + path)
			Expect(err).NotTo(HaveOccurred())
			Expect(response.StatusCode).To(Equal(stdhttp.StatusOK))
		}
		before := commonshttp.NewClient().InsecureSkipVerify(true)
		var seen []string
		record := func(name string) middlewares.Middleware {
			return func(next stdhttp.RoundTripper) stdhttp.RoundTripper {
				return middlewares.RoundTripperFunc(func(r *stdhttp.Request) (*stdhttp.Response, error) {
					seen = append(seen, name+" "+r.URL.Path)
					return next.RoundTrip(r)
				})
			}
		}
		first := middlewares.Observe(record("first"))
		DeferCleanup(first)
		second := middlewares.Observe(record("second"))
		DeferCleanup(second)

		get(before, "/moved")
		first()
		get(commonshttp.NewClient().InsecureSkipVerify(true), "/after")
		second()
		get(before, "/released")

		Expect(seen).To(Equal([]string{"first /moved", "second /moved", "first /here", "second /here", "second /after"}))
	})
})
