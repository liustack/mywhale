package view

import (
	_ "embed"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/page"
)

// scheme serves a page and what lies next to it. There is no file:// in it, whose
// pages are let near other files by the system.
const scheme = "mywhale-page"

// policy lets a page use what it brings itself and what lies in its folder, and
// reach nothing. fetch is left out for files too: a browser that opens the page
// from the disk does not allow it either.
const policy = "default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' blob: data: " + own + "; style-src 'unsafe-inline' data: " + own +
	"; img-src data: blob: " + own + "; font-src data: " + own + "; media-src data: blob: " + own +
	"; worker-src blob:; connect-src data: blob:; frame-src 'none'; object-src 'none'; form-action 'none'; base-uri 'none'"

const own = scheme + ":"

// rules are for WebKit itself and block every address, also those no policy knows
// of.
const rules = `[{"trigger":{"url-filter":".*"},"action":{"type":"block"}},` +
	`{"trigger":{"url-filter":"^` + scheme + `:"},"action":{"type":"ignore-previous-rules"}},` +
	`{"trigger":{"url-filter":"^blob:"},"action":{"type":"ignore-previous-rules"}},` +
	`{"trigger":{"url-filter":"^data:"},"action":{"type":"ignore-previous-rules"}}]`

// preload runs before the scripts of the page, in its iframes too. It keeps
// nothing in, the page could undo it.
//
//go:embed preload.js
var preload string

const (
	// frames counts what the system let the page draw, whether it has an
	// animation or not.
	frames = `window[Symbol.for("mywhale.frames")]`
	wanted = `window[Symbol.for("mywhale.wanted")]`
)

// shown are the pages being shown, by the host of their address, which nobody
// else can know.
type shown struct {
	mu  sync.Mutex
	all map[string]*visit
}

func (s *shown) add(v *visit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all == nil {
		s.all = map[string]*visit{}
	}
	s.all[v.host] = v
}

func (s *shown) drop(v *visit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.all, v.host)
}

func (s *shown) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	v := s.all[r.URL.Host]
	s.mu.Unlock()
	if v == nil {
		http.NotFound(w, r)
		return
	}
	v.serve(w, r)
}

func (s *visit) dir() string { return filepath.Dir(s.path) }

// url has the whole path in it, so that a relative address in the page means what
// it does to a browser that opens the file.
func (s *visit) url() string {
	return (&url.URL{Scheme: scheme, Host: s.host, Path: filepath.ToSlash(s.path)}).String()
}

// name is what a file of an address is called for the whale.
func (s *visit) name(path string) string {
	if rel, err := filepath.Rel(s.dir(), filepath.FromSlash(path)); err == nil {
		return rel
	}
	return path
}

func (s *visit) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", policy)
	h.Set("Cache-Control", "no-store")
	h.Set("X-DNS-Prefetch-Control", "off")
	path := filepath.Clean(filepath.FromSlash(r.URL.Path))
	if path == s.path {
		// No encoding: a page that does not say its own is as garbled here as it
		// will be for the user.
		h.Set("Content-Type", "text/html")
		w.Write(s.body)
		return
	}
	// The root gives nothing outside of the folder, through a link either.
	name := s.name(path)
	info, err := s.root.Stat(name)
	if err != nil || !info.Mode().IsRegular() {
		s.missing(name)
		http.NotFound(w, r)
		return
	}
	f, err := s.root.Open(name)
	if err != nil {
		s.missing(name)
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	s.mu.Lock()
	s.found.Beside()
	s.mu.Unlock()
	h.Set("Content-Type", contentType(name))
	http.ServeContent(w, r, "", time.Time{}, f)
}

func contentType(name string) string {
	switch ext := strings.ToLower(filepath.Ext(name)); ext {
	case ".js", ".mjs":
		return "text/javascript" // whatever this computer says it is
	default:
		if t := mime.TypeByExtension(ext); t != "" {
			return t
		}
	}
	return "application/octet-stream"
}

func (s *visit) missing(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.found.Missing(name)
}

// listen hears what goes wrong in the page. All of it comes on the main thread.
func (s *visit) listen() {
	p := s.in.Page()
	p.OnDidNavigate(func(string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.pid = p.ProcessID()
	})
	p.OnDidFinishLoad(sync.OnceFunc(func() { close(s.loaded) }))
	p.OnRenderProcessGone(func(string) {
		s.mu.Lock()
		s.pid = 0
		s.mu.Unlock()
		s.over()
	})
	p.OnConsoleMessage(func(m mygo.ConsoleMessage) {
		if !m.Uncaught {
			return
		}
		e := page.Error{Line: m.Line, Text: strings.TrimPrefix(m.Text, "Uncaught ")}
		if u, err := url.Parse(m.URL); err == nil && u.Scheme == scheme {
			e.File = s.name(u.Path)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.found.Error(e)
	})
	p.OnResourceFailed(s.failed)
	// The page stays where it is. A place within it is another matter.
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if to, _, _ := strings.Cut(e.URL, "#"); to != s.url() {
			e.PreventDefault()
			if e.UserInitiated {
				s.lead(e.URL)
			}
		}
	})
	// The menu of the page itself only holds what loads something: another page, a
	// file to keep. Text can be copied.
	p.OnContextMenu(func(e *mygo.ContextMenuEvent) {
		if e.SelectionText == "" && !e.Editable {
			e.PreventDefault()
		}
	})
	p.SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
		if r.UserInitiated {
			s.lead(r.URL)
		}
		return nil
	})
}

func (s *visit) lead(address string) {
	if s.leads != nil {
		s.leads(address)
	}
}

// failed sorts what the page did not get into what is not there and what it
// wanted from outside.
func (s *visit) failed(f mygo.ResourceFailure) {
	u, err := url.Parse(f.URL)
	if err != nil {
		u = &url.URL{Scheme: "unknown"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case u.Scheme == scheme && f.Kind == mygo.ResourceNavigation:
		s.found.Error(page.Error{Text: "The page tried to go to " + s.name(u.Path) + " by itself"})
	case u.Scheme == scheme || u.Scheme == "file":
		s.found.Missing(s.name(u.Path))
	case f.Kind == mygo.ResourceWebRTC && f.URL == "":
		s.found.Network("WebRTC")
	case u.Scheme == "", u.Scheme == "data", u.Scheme == "blob", u.Scheme == "about":
		// Something it brings itself, in a place where that is not allowed.
		if f.Blocked {
			s.found.Error(page.Error{File: s.source(f), Line: f.Line, Text: "A " + string(f.Kind) + " from " + scheming(f.URL) + " is not allowed"})
		}
	default:
		s.found.Network(f.URL)
	}
}

func (s *visit) source(f mygo.ResourceFailure) string {
	if u, err := url.Parse(f.Source); err == nil && u.Scheme == scheme {
		return s.name(u.Path)
	}
	return ""
}

// scheming is the scheme of an address, which is all that is worth telling of one
// that holds the thing itself.
func scheming(address string) string {
	s, _, _ := strings.Cut(address, ":")
	return s
}
