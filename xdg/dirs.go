// Package xdg resolves application paths without creating directories.
package xdg

import (
	"fmt"
	"os"
	"path/filepath"
)

// CacheDir honors XDG_CACHE_HOME even where os.UserCacheDir ignores it.
func CacheDir(parts ...string) (string, error) {
	root := os.Getenv("XDG_CACHE_HOME")
	if root == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		root = dir
	}
	return resolve("XDG_CACHE_HOME", root, parts)
}

// DataDir returns persistent user data under XDG_DATA_HOME or ~/.local/share.
func DataDir(parts ...string) (string, error) {
	root := os.Getenv("XDG_DATA_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, ".local", "share")
	}
	return resolve("XDG_DATA_HOME", root, parts)
}

func resolve(name, root string, parts []string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("%s must be absolute, got %q", name, root)
	}
	sub := filepath.Join(parts...)
	if sub != "" && !filepath.IsLocal(sub) {
		return "", fmt.Errorf("invalid path under %s: %q", name, sub)
	}
	return filepath.Join(root, sub), nil
}
