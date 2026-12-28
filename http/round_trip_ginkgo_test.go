package http

import (
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Client as a http.RoundTripper", func() {
	type sent struct {
		URI, Host, Body string
		Length          int64
		Many, Default   []string
	}

	It("sends the request it is given, and its defaults only where that has none", func() {
		var got sent
		server := httptest.NewServer(stdhttp.HandlerFunc(func(_ stdhttp.ResponseWriter, r *stdhttp.Request) {
			body, _ := io.ReadAll(r.Body)
			got = sent{r.RequestURI, r.Host, string(body), r.ContentLength, r.Header.Values("X-Many"), r.Header.Values("X-Default")}
		}))
		DeferCleanup(server.Close)
		client := NewClient().Header("X-Many", "default").Header("X-Default", "default")
		send := func(change func(*stdhttp.Request)) sent {
			GinkgoHelper()
			request, err := stdhttp.NewRequest(stdhttp.MethodPost, server.URL+"/a%2Fb?b=2&a=1&a=x%20y", strings.NewReader("hello"))
			Expect(err).NotTo(HaveOccurred())
			request.Header["X-Many"] = []string{"one", "two"}
			change(request)
			response, err := client.RoundTrip(request)
			Expect(err).NotTo(HaveOccurred())
			Expect(response.Body.Close()).To(Succeed())
			return got
		}
		host := strings.TrimPrefix(server.URL, "http://")
		want := sent{"/a%2Fb?b=2&a=1&a=x%20y", host, "hello", 5, []string{"one", "two"}, []string{"default"}}
		Expect(send(func(*stdhttp.Request) {})).To(Equal(want))

		want.Host = "other.example"
		Expect(send(func(r *stdhttp.Request) { r.Host = "other.example" })).To(Equal(want))

		want.Host, want.Length = host, -1
		Expect(send(func(r *stdhttp.Request) { r.ContentLength = -1 })).To(Equal(want), "a stream has no length")
	})

	It("lets a request choose its host over a default", func() {
		var host string
		server := httptest.NewServer(stdhttp.HandlerFunc(func(_ stdhttp.ResponseWriter, r *stdhttp.Request) { host = r.Host }))
		DeferCleanup(server.Close)
		request, err := stdhttp.NewRequest(stdhttp.MethodGet, server.URL, nil)
		Expect(err).NotTo(HaveOccurred())
		request.Host = "asked.example"
		response, err := NewClient().Header("Host", "default.example").RoundTrip(request)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Body.Close()).To(Succeed())
		Expect(host).To(Equal("asked.example"))
	})

	It("leaves a redirect that would send a body again to its caller", func() {
		var asked []string
		server := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			asked = append(asked, r.URL.Path)
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(stdhttp.StatusTemporaryRedirect)
		}))
		DeferCleanup(server.Close)
		caller := &stdhttp.Client{Transport: NewClient(), CheckRedirect: func(*stdhttp.Request, []*stdhttp.Request) error { return stdhttp.ErrUseLastResponse }}
		response, err := caller.Post(server.URL+"/first", "text/plain", strings.NewReader("hello"))
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Body.Close()).To(Succeed())
		Expect(response.StatusCode).To(Equal(stdhttp.StatusTemporaryRedirect))
		Expect(asked).To(Equal([]string{"/first"}))
	})

	It("refuses a request with two credentials", func() {
		request := httptest.NewRequest(stdhttp.MethodGet, "http://127.0.0.1:1", nil)
		request.Header["Authorization"] = []string{"Bearer a", "Bearer b"}
		_, err := NewClient().RoundTrip(request)
		Expect(err).To(MatchError(ContainSubstring("more than one Authorization")))
		Expect(err.Error()).NotTo(ContainSubstring("Bearer"))
	})
})
