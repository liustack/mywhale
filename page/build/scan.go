package build

import (
	"regexp"
	"strings"
)

// A script that loads a file under its name gets nothing once the page is on its
// own, and no bundler tells of it. So the strings of a script are read for names
// of files and addresses. This is a hint for the usual ways of writing it. What
// it does not see, page_check does when the page runs.

// literal is one string of a script.
type literal struct {
	line   int
	text   string // what is put into a template is written ${}
	before string // the code in front of it, without comments
}

// literals finds the strings of a script. It knows as much of the language as it
// takes not to mistake a comment or a regular expression for one.
func literals(js string) []literal {
	s := scanner{js: js, line: 1}
	s.code(false)
	return s.found
}

type scanner struct {
	js    string
	at    int
	line  int
	done  []byte // the code so far
	found []literal
}

const kept = 80 // of the code in front of a string

func (s *scanner) next() byte {
	c := s.js[s.at]
	if s.at++; c == '\n' {
		s.line++
	}
	return c
}

func (s *scanner) sees(what string) bool { return strings.HasPrefix(s.js[s.at:], what) }

func (s *scanner) skipTo(end string) {
	for s.at < len(s.js) && !s.sees(end) {
		s.next()
	}
}

func (s *scanner) put(text string) {
	if len(text) > 30 {
		text = "…"
	}
	if s.done = append(s.done, text...); len(s.done) > 4*kept {
		s.done = append(s.done[:0], s.done[len(s.done)-kept:]...)
	}
}

func (s *scanner) before() string {
	return strings.TrimSpace(string(s.done[max(0, len(s.done)-kept):]))
}

// code reads on to the end, or to the bracket that closes a part of a template.
func (s *scanner) code(inTemplate bool) {
	for open := 0; s.at < len(s.js); {
		switch c := s.js[s.at]; {
		case s.sees("//"):
			s.skipTo("\n")
		case s.sees("/*"):
			s.skipTo("*/")
			s.at = min(s.at+2, len(s.js))
		case c == '"' || c == '\'':
			s.quoted(c)
		case c == '`':
			s.template()
		case c == '/' && s.startsPattern():
			s.pattern()
		default:
			switch {
			case c == '{':
				open++
			case c == '}' && open == 0 && inTemplate:
				return
			case c == '}':
				open--
			}
			s.put(string([]byte{s.next()}))
		}
	}
}

func (s *scanner) quoted(end byte) {
	l := literal{line: s.line, before: s.before()}
	var text strings.Builder
	for s.next(); s.at < len(s.js) && s.js[s.at] != end && s.js[s.at] != '\n'; {
		s.char(&text)
	}
	if s.at < len(s.js) && s.js[s.at] == end {
		s.next()
	}
	l.text = text.String()
	s.found = append(s.found, l)
	s.put(`"` + l.text + `"`)
}

// char takes one character of a string, or what a backslash makes of it.
func (s *scanner) char(to *strings.Builder) {
	c := s.next()
	if c == '\\' && s.at < len(s.js) {
		switch c = s.next(); c {
		case 'n', 't', 'r':
			c = ' '
		case '\n':
			return
		}
	}
	to.WriteByte(c)
}

func (s *scanner) template() {
	l := literal{line: s.line, before: s.before()}
	var text strings.Builder
	for s.next(); s.at < len(s.js) && s.js[s.at] != '`'; {
		if !s.sees("${") {
			s.char(&text)
			continue
		}
		s.at += 2
		s.code(true)
		text.WriteString("${}")
		if s.at < len(s.js) {
			s.next()
		}
	}
	if s.at < len(s.js) {
		s.next()
	}
	l.text = text.String()
	s.found = append(s.found, l)
	s.put(`"` + l.text + `"`)
}

var beforePattern = regexp.MustCompile(`(^|[(,=:\[!&|?{};~+\-*%<>^]|\b(return|typeof|case|in|of|delete|void|throw|new|do|else))$`)

// startsPattern tells a regular expression from a division.
func (s *scanner) startsPattern() bool { return beforePattern.MatchString(s.before()) }

func (s *scanner) pattern() {
	s.next()
	for class := false; s.at < len(s.js) && s.js[s.at] != '\n'; {
		c := s.next()
		switch {
		case c == '\\' && s.at < len(s.js):
			s.next()
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			s.put(")") // a value, as far as what follows goes
			return
		}
	}
}

var (
	// loads is code that loads whatever it is given.
	loads = regexp.MustCompile(`(\b(fetch|importScripts|sendBeacon|load|loadAsync|Worker|SharedWorker|WebSocket|EventSource|Audio|Request)\s*\(|\.open\(\s*"[A-Za-z]+"\s*,|\.(src|srcset|poster)\s*=|setAttribute\(\s*"(src|poster)"\s*,)\s*$`)
	// imports is code that names what the bundler has taken care of.
	imported = regexp.MustCompile(`\b(from|import)\s*\(?\s*$`)
	// inText is what loads something in HTML or CSS that is written in a string.
	inText = regexp.MustCompile(`(?:\b(?:src|poster)\s*=\s*["']?|\burl\(\s*["']?)([^"'\s>)]+)`)
	hosts  = regexp.MustCompile(`^(?i)((https?|wss?):)?//[\w-]+(\.[\w-]+)*(:\d+)?([/?#]|$)`)
	media  = regexp.MustCompile(`(?i)\.(js|mjs|css|json|gltf|exr|ktx2|obj|mtl|stl|ply|fbx|drc)$`)
	// computed is an import of a name that is only known once the page runs.
	computed = regexp.MustCompile("\\bimport\\s*\\(\\s*[^\\s\"'`)]")
)

func isAsset(path string) bool {
	return assets[ext(path)] != "" || texts[ext(path)] || media.MatchString(path)
}

// use is a file or an address that a script names.
type use struct {
	line  int
	ref   string
	loads bool // for sure, and not only by its look
}

// uses gives what the strings of a script name. The strings of code that somebody
// else wrote hold a lot of addresses, so whether one is loaded matters.
func uses(js string) []use {
	var all []use
	for _, l := range literals(js) {
		if imported.MatchString(l.before) {
			continue
		}
		switch {
		case loads.MatchString(l.before):
			all = append(all, use{l.line, l.text, true})
		case hosts.MatchString(l.text) || !strings.ContainsAny(l.text, "<>\n\"'") && isAsset(l.text):
			all = append(all, use{l.line, l.text, false})
		default:
			for _, m := range inText.FindAllStringSubmatchIndex(l.text, -1) {
				all = append(all, use{l.line + strings.Count(l.text[:m[0]], "\n"), l.text[m[2]:m[3]], true})
			}
		}
	}
	return all
}
