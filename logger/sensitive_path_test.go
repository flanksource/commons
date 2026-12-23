package logger

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("bodies served by credential paths", func() {
	const body = `{"items":[{"data":{"tls.crt":"` + fakeSecretKey + `"}}]}`

	DescribeTable("prints a body unless its path serves credentials", func(path string, printed bool) {
		output := dumpExchange(loggedExchange{
			path: path, contentType: "application/json", body: body, responseType: "application/json", response: body,
		})
		Expect(IsSensitivePath(path)).To(Equal(!printed))
		Expect(output).To(And(ContainSubstring(path), ContainSubstring("200 OK")), "the request itself must still be logged")
		if printed {
			Expect(output).To(ContainSubstring(fakeSecretKey))
			return
		}
		Expect(output).ToNot(ContainSubstring(fakeSecretKey))
		Expect(output).To(ContainSubstring("body hidden"))
	},
		Entry("secrets in every namespace", "/api/v1/secrets", false),
		Entry("a namespace's secrets", "/api/v1/namespaces/default/secrets", false),
		Entry("one secret", "/api/v1/namespaces/default/secrets/example", false),
		Entry("watched secrets", "/api/v1/watch/namespaces/default/secrets", false),
		Entry("secrets behind a proxy prefix", "/k8s/clusters/example/api/v1/secrets", false),
		Entry("a service account's token", "/api/v1/namespaces/default/serviceaccounts/app/token", false),
		Entry("connections", "/apis/mission-control.flanksource.com/v1/namespaces/default/connections/one", false),
		Entry("config maps", "/api/v1/namespaces/default/configmaps", true),
		Entry("a pod named secrets", "/api/v1/namespaces/default/pods/secrets", true),
		Entry("a service account", "/api/v1/namespaces/default/serviceaccounts/app", true),
	)
})
