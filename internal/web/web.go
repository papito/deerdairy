// Package web decides who can reach the journal, and answers their requests.
package web

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/ui"
)

type Server struct {
	app         *app.App
	host        string
	openBrowser func(address string) error
	sessions    *sessions
	tries       *tries
	router      *http.ServeMux
	static      map[string]bool // the patterns of the page's own files
}

// New also returns the token for the running file, which can only open a tab.
func New(a *app.App, openBrowser func(address string) error, now func() time.Time) (*Server, secret) {
	sessions, tab := newSessions(now)
	s := &Server{app: a, host: fmt.Sprint("127.0.0.1:", a.Port()), openBrowser: openBrowser, sessions: sessions, tries: newTries(now)}
	s.setRoutes(s.routes())
	return s, tab
}

// OpenTab opens the browser with a token that starts one session.
func (s *Server) OpenTab() error {
	return s.openBrowser("http://" + s.host + "/#" + s.sessions.newLaunch().Reveal())
}

func (s *Server) setRoutes(routes []route) {
	s.router, s.static = http.NewServeMux(), make(map[string]bool)
	methods := make(map[string][]string)
	handle := func(pattern string, handler http.HandlerFunc) {
		s.router.HandleFunc(pattern, handler)
		method, path, _ := strings.Cut(pattern, " ")
		methods[path] = append(methods[path], method)
	}
	for pattern, handler := range staticFiles(ui.Files()) {
		s.static[pattern] = true
		handle(pattern, handler)
	}
	for _, route := range routes {
		handle(route.pattern, s.guarded(route))
	}
	for path, allowed := range methods {
		s.router.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			fail(w.(*response), r.Pattern, errWrongMethod)
		})
	}
}

func (s *Server) guarded(route route) http.HandlerFunc {
	if route.guard.handle == nil {
		panic(route.pattern + " does not say who can use it")
	}
	return func(w http.ResponseWriter, r *http.Request) {
		handle, err := s.sessions.check(r, route.guard.access)
		if err == nil {
			err = route.guard.handle(w, r, handle)
		}
		if gone := context.Cause(r.Context()); err != nil && !errors.Is(err, gone) {
			fail(w.(*response), route.pattern, err)
		}
	}
}

var headers = map[string]string{
	"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; " +
		"font-src 'self'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'",
	"Cache-Control":                "no-store",
	"X-Content-Type-Options":       "nosniff",
	"Referrer-Policy":              "no-referrer",
	"Cross-Origin-Resource-Policy": "same-origin",
	"Cross-Origin-Opener-Policy":   "same-origin",
	"Permissions-Policy":           "microphone=(self), camera=(), geolocation=()",
}

func (s *Server) ServeHTTP(writer http.ResponseWriter, r *http.Request) {
	start, w := time.Now(), &response{ResponseWriter: writer}
	for name, value := range headers {
		w.Header().Set(name, value)
	}
	_, pattern := s.router.Handler(r)
	if asked := r.URL.EscapedPath(); path.Clean(asked) != asked {
		pattern = "" // the router would redirect it
	}
	defer func() {
		slog.Debug("answered a request", "route", pattern, "status", w.status, "took", time.Since(start))
	}()
	defer func() {
		value := recover()
		if err, isError := value.(error); isError && errors.Is(err, http.ErrAbortHandler) {
			panic(value)
		} else if value != nil {
			app.LogPanic(value)
			fail(w, pattern, errInternal)
		}
	}()
	if !s.trusts(r, pattern) {
		fail(w, pattern, errRefused)
	} else if pattern == "" {
		fail(w, pattern, errNotFound)
	} else {
		s.router.ServeHTTP(w, r)
	}
}

var crossOrigin = http.NewCrossOriginProtection()

// trusts refuses requests that other websites caused. Only the page's own files can be opened from anywhere, and they hold no
// secrets.
func (s *Server) trusts(r *http.Request, pattern string) bool {
	// Go takes the host from the address if that has one, and ignores the header.
	if !strings.HasPrefix(r.RequestURI, "/") || r.Host != s.host {
		return false
	}
	site := r.Header["Sec-Fetch-Site"]
	return (s.static[pattern] || len(site) == 1 && site[0] == "same-origin") && crossOrigin.Check(r) == nil
}

// The types are fixed here, because Go would ask the operating system, where other programs can change them.
var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
}

// staticFiles reads all files in advance, so no request can name another one.
func staticFiles(files fs.FS) map[string]http.HandlerFunc {
	handlers := make(map[string]http.HandlerFunc)
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(files, name)
		contentType, known := contentTypes[path.Ext(name)]
		if !known {
			panic("there is no content type for " + name)
		}
		pattern := "GET /" + name
		if name == "index.html" {
			pattern = "GET /{$}"
		}
		handlers[pattern] = func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			_, _ = w.Write(content) // fails only if the page is gone
		}
		return err
	})
	if err != nil {
		panic(err)
	}
	return handlers
}
