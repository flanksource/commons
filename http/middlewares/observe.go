package middlewares

import (
	"net/http"
	"sync"
	"sync/atomic"
)

type observer struct{ middleware Middleware }

var observers struct {
	sync.Mutex
	active atomic.Pointer[[]*observer]
}

// Observe wraps the transport of every request each commons HTTP client sends,
// however and whenever the client was built, until release is called. It sees a
// request as it goes on the wire, once per redirect hop and with its
// authentication, so an observer that records requests must redact them. The
// first observer registered is the outermost.
func Observe(middleware Middleware) (release func()) {
	if middleware == nil {
		panic("HTTP observer must not be nil")
	}
	added := &observer{middleware: middleware}
	observers.Lock()
	defer observers.Unlock()
	replaceObservers(func(o *observer) bool { return true }, added)
	return func() {
		observers.Lock()
		defer observers.Unlock()
		replaceObservers(func(o *observer) bool { return o != added })
	}
}

// replaceObservers publishes a new list, as requests read it without the lock.
func replaceObservers(keep func(*observer) bool, added ...*observer) {
	var next []*observer
	if current := observers.active.Load(); current != nil {
		for _, o := range *current {
			if keep(o) {
				next = append(next, o)
			}
		}
	}
	next = append(next, added...)
	observers.active.Store(&next)
}

// Observed is next wrapped by the registered observers, or next itself when
// there are none.
func Observed(next http.RoundTripper) http.RoundTripper {
	active := observers.active.Load()
	if active == nil {
		return next
	}
	for i := len(*active) - 1; i >= 0; i-- {
		next = (*active)[i].middleware(next)
	}
	return next
}
