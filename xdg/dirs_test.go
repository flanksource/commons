package xdg_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/flanksource/commons/xdg"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestDirs(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "XDG directories")
}

var _ = Describe("Application directories", func() {
	It("separates cache and data even when the OS ignores XDG", func() {
		base := GinkgoT().TempDir()
		GinkgoT().Setenv("XDG_CACHE_HOME", filepath.Join(base, "cache"))
		GinkgoT().Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
		Expect(xdg.CacheDir("app", "bin")).To(Equal(filepath.Join(base, "cache", "app", "bin")))
		Expect(xdg.DataDir("app", "postgres")).To(Equal(filepath.Join(base, "data", "app", "postgres")))
		Expect(filepath.Join(base, "data")).NotTo(BeADirectory())
	})
	It("uses platform cache and local share defaults", func() {
		GinkgoT().Setenv("XDG_CACHE_HOME", "")
		GinkgoT().Setenv("XDG_DATA_HOME", "")
		cache, err := os.UserCacheDir()
		Expect(err).NotTo(HaveOccurred())
		home, err := os.UserHomeDir()
		Expect(err).NotTo(HaveOccurred())
		Expect(xdg.CacheDir()).To(Equal(cache))
		Expect(xdg.DataDir()).To(Equal(filepath.Join(home, ".local", "share")))
	})
	It("rejects relative roots instead of writing into a checkout", func() {
		GinkgoT().Setenv("XDG_CACHE_HOME", "relative")
		GinkgoT().Setenv("XDG_DATA_HOME", "relative")
		_, err := xdg.CacheDir()
		Expect(err).To(MatchError(ContainSubstring("XDG_CACHE_HOME must be absolute")))
		_, err = xdg.DataDir()
		Expect(err).To(MatchError(ContainSubstring("XDG_DATA_HOME must be absolute")))
	})
})
