package http_test

import (
	"context"
	"net"
	stdhttp "net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/oauth2"

	commonshttp "github.com/flanksource/commons/http"
	"github.com/flanksource/commons/http/middlewares"
	"github.com/flanksource/commons/http/middlewares/bearer"
)

var _ = Describe("observing every client's requests", func() {
	observe := func(record func(*stdhttp.Request)) func() {
		return middlewares.Observe(func(next stdhttp.RoundTripper) stdhttp.RoundTripper {
			return middlewares.RoundTripperFunc(func(r *stdhttp.Request) (*stdhttp.Response, error) {
				record(r)
				return next.RoundTrip(r)
			})
		})
	}

	It("sees the authorization header added by Use on the transmitted request", func() {
		server := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			w.Header().Set("Received-Authorization", r.Header.Get("Authorization"))
		}))
		DeferCleanup(server.Close)
		client := commonshttp.NewClient().Use(bearer.New(oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "example"})))
		var seen []string
		DeferCleanup(observe(func(r *stdhttp.Request) {
			seen = append(seen, r.Header.Get("Authorization"))
		}))

		response, err := client.R(context.Background()).Get(server.URL)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Header.Get("Received-Authorization")).To(Equal("Bearer example"))
		Expect(seen).To(Equal([]string{"Bearer example"}))
	})

	It("applies observer changes between redirect hops", func() {
		server := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			if r.URL.Path == "/start" {
				stdhttp.Redirect(w, r, "/end", stdhttp.StatusFound)
			}
		}))
		DeferCleanup(server.Close)
		var seen []string
		var release func()
		release = observe(func(r *stdhttp.Request) {
			seen = append(seen, "first "+r.URL.Path)
			release()
			DeferCleanup(observe(func(req *stdhttp.Request) {
				seen = append(seen, "second "+req.URL.Path)
			}))
		})
		DeferCleanup(release)

		_, err := commonshttp.NewClient().R(context.Background()).Get(server.URL + "/start")
		Expect(err).NotTo(HaveOccurred())
		Expect(seen).To(Equal([]string{"first /start", "second /end"}))
	})

	It("leaves a middleware able to reach and replace the transport beneath, and still sees each request once", func() {
		server := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) {}))
		DeferCleanup(server.Close)
		var seen []string
		DeferCleanup(observe(func(r *stdhttp.Request) { seen = append(seen, r.URL.Path) }))
		dialled := 0
		var over func(stdhttp.RoundTripper) stdhttp.RoundTripper
		over = func(next stdhttp.RoundTripper) stdhttp.RoundTripper {
			if around, is := next.(commonshttp.TransportWrapper); is {
				return around.Rewrap(over(around.Unwrap()))
			}
			own, is := next.(*stdhttp.Transport)
			Expect(is).To(BeTrue(), "%T", next)
			transport := own.Clone()
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				dialled++
				return (&net.Dialer{}).DialContext(ctx, network, address)
			}
			return transport
		}

		_, err := commonshttp.NewClient().Use(over).R(context.Background()).Get(server.URL + "/through")
		Expect(err).NotTo(HaveOccurred())
		Expect(seen).To(Equal([]string{"/through"}))
		Expect(dialled).To(Equal(1))
	})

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
		record := func(name string) func(*stdhttp.Request) {
			return func(r *stdhttp.Request) {
				seen = append(seen, name+" "+r.URL.Path)
			}
		}
		first := observe(record("first"))
		DeferCleanup(first)
		second := observe(record("second"))
		DeferCleanup(second)

		get(before, "/moved")
		first()
		get(commonshttp.NewClient().InsecureSkipVerify(true), "/after")
		second()
		get(before, "/released")

		Expect(seen).To(Equal([]string{"first /moved", "second /moved", "first /here", "second /here", "second /after"}))
	})
})
