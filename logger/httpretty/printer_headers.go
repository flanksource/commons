package httpretty

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/flanksource/commons/logger/httpretty/internal/color"
	"github.com/flanksource/commons/logger/httpretty/internal/header"
)

func (p *printer) printHeaders(prefix rune, h http.Header) {
	if !p.logger.SkipSanitize {
		h = header.Sanitize(header.DefaultSanitizers, h)
		h = redactHeaders(h, p.logger.RedactedHeaders)
	}

	longest, sorted := sortHeaderKeys(h, p.logger.cloneSkipHeader())
	for _, key := range sorted {
		for _, v := range h[key] {
			var pad string
			if p.logger.Align {
				pad = strings.Repeat(" ", longest-len(key))
			}
			p.printf("%c %s%s %s%s\n", prefix,
				p.format(color.FgBlue, color.Bold, key),
				p.format(color.FgRed, ":"),
				pad,
				p.format(color.FgYellow, v))
		}
	}
}

func redactHeaders(h http.Header, patterns []string) http.Header {
	out := h.Clone()
	for key, values := range out {
		sensitive := redactor.Header(key) || matchHeaderPattern(key, patterns...)
		for i, value := range values {
			if sensitive {
				values[i] = redactHeaderValue(key, value)
			} else if key == "Location" || key == "Content-Location" || key == "Referer" {
				values[i] = redactor.URL(value)
			} else if _, err := url.Parse(value); strings.Contains(value, "://") || (err != nil && strings.Contains(value, "?")) {
				values[i] = redactor.Text(value)
			} else if strings.Contains(value, "?") {
				values[i] = redactor.URL(value)
			}
		}
	}
	return out
}

func matchHeaderPattern(item string, patterns ...string) bool {
	itemLower := strings.ToLower(http.CanonicalHeaderKey(item))
	for _, pattern := range patterns {
		patternLower := strings.ToLower(http.CanonicalHeaderKey(strings.TrimSpace(pattern)))
		switch {
		case patternLower == "" || patternLower == "!":
			continue
		case patternLower == "*":
			return true
		case strings.HasPrefix(patternLower, "*") && strings.HasSuffix(patternLower, "*"):
			if strings.Contains(itemLower, strings.Trim(patternLower, "*")) {
				return true
			}
		case strings.HasPrefix(patternLower, "*"):
			if strings.HasSuffix(itemLower, strings.TrimPrefix(patternLower, "*")) {
				return true
			}
		case strings.HasSuffix(patternLower, "*"):
			if strings.HasPrefix(itemLower, strings.TrimSuffix(patternLower, "*")) {
				return true
			}
		case itemLower == patternLower:
			return true
		}
	}
	return false
}

// redactHeaderValue keeps the scheme of an authorization header; the first word
// of any other header may be part of the credential.
func redactHeaderValue(key, value string) string {
	if value == "" {
		return ""
	}
	scheme, credential, ok := strings.Cut(value, " ")
	if ok && credential != "" && strings.Contains(strings.ToLower(key), "authorization") {
		return scheme + " " + strings.Repeat("█", 8)
	}
	return strings.Repeat("█", 8)
}

func sortHeaderKeys(h http.Header, skipped map[string]struct{}) (int, []string) {
	var (
		keys    = make([]string, 0, len(h))
		longest int
	)
	for key := range h {
		if _, skip := skipped[key]; skip {
			continue
		}
		keys = append(keys, key)
		if l := len(key); l > longest {
			longest = l
		}
	}
	sort.Strings(keys)
	if i := slices.Index(keys, "Host"); i > -1 {
		keys = append([]string{"Host"}, slices.Delete(keys, i, i+1)...)
	}
	return longest, keys
}

func (p *printer) printRequestHeader(req *http.Request) {
	uri := req.URL.String()
	if req.URL.Host == "" {
		host := req.Host
		if host == "" {
			host = req.Header.Get("Host")
		}
		scheme := req.URL.Scheme
		if scheme == "" {
			if req.TLS != nil {
				scheme = "https"
			} else {
				scheme = "http"
			}
		}
		uri = fmt.Sprintf("%s://%s%s", scheme, host, req.URL.RequestURI())
	}

	proto := ""
	if req.Proto != "" && req.Proto != "HTTP/1.1" {
		proto = " " + p.format(color.FgBlue, req.Proto)
	}

	p.printf("%s %s%s\n",
		p.format(color.FgBlue, color.Bold, req.Method),
		p.format(color.FgYellow, redactor.URL(uri)),
		proto)
	p.printHeaders('>', addRequestHeaders(req))
	p.println()
}

func addRequestHeaders(req *http.Request) http.Header {
	cp := http.Header{}
	for k, v := range req.Header {
		cp[k] = v
	}

	if len(req.Header.Values("Content-Length")) == 0 && req.ContentLength > 0 {
		cp.Set("Content-Length", fmt.Sprintf("%d", req.ContentLength))
	}

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	if host != "" && host != req.URL.Host {
		cp.Set("Host", host)
	}
	return cp
}
