// Package build puts a page and everything it uses into one .html file, for a
// whale to hand over. The scripts and styles are put together by esbuild. What
// is not in the file afterwards would be missing for the user, so a page is
// either whole or not there.
package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/html"
)

// Result is what came of a page.
type Result struct {
	Page      []byte    // nil when there are Problems
	Libraries []string  // that are in it, with their versions
	Notes     []Problem // that may be meant
	Problems  []Problem
}

// Page puts the page at a path together. It writes nothing.
func Page(path string) Result {
	b := builder{name: filepath.Base(path), dir: filepath.Dir(path), libs: map[string]bool{}}
	text, err := os.ReadFile(path)
	if err != nil {
		return Result{Problems: []Problem{{File: b.name, Text: "It " + why(err) + "."}}}
	}
	b.read(text)
	out := bytes.Join(b.parts, nil)
	if len(b.problems) == 0 {
		b.problems = Check(out)
	}
	r := Result{Notes: b.notes, Problems: b.problems}
	if len(r.Problems) > 0 {
		return r
	}
	r.Page = out
	if b.libs[three] {
		r.Libraries = append(r.Libraries, three+" "+ThreeVersion)
	}
	return r
}

type builder struct {
	name, dir string // of the page
	parts     [][]byte
	modules   []module
	module    int // the part they go to, all as one, as that is how they run: once, after the page is read
	late      []byte
	charset   bool

	mu              sync.Mutex // for libs, while esbuild runs
	libs            map[string]bool
	problems, notes []Problem
}

// module is a <script type="module">, either in the page or in a file.
type module struct {
	line       int
	text, file string
}

func (b *builder) problem(line int, text string, args ...any) {
	b.problems = add(b.problems, Problem{b.name, line, fmt.Sprintf(text, args...)})
}

func (b *builder) put(part []byte) { b.parts = append(b.parts, part) }

const offline = "The page has no network, neither in the app nor for this command."

func onNetwork(ref string) string {
	text := fmt.Sprintf("%s is on the network. %s Save it next to the page and name it there.", short(ref), offline)
	switch {
	case strings.Contains(ref, three):
		text = fmt.Sprintf("%s is on the network. %s Take it out and write import * as THREE from \"three\" in a <script type=\"module\">: that library comes along, see mywhale page guide.", short(ref), offline)
	case strings.Contains(ref, "fonts."):
		text = fmt.Sprintf("%s is on the network. %s Use a font of the system, as in font-family: system-ui.", short(ref), offline)
	}
	return text
}

func short(s string) string {
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return s
}

// read goes through the page once. What it does not touch stays as it was, to the
// letter.
func (b *builder) read(page []byte) {
	z := html.NewTokenizer(bytes.NewReader(page))
	line, end := 1, -1
	next := func() (html.TokenType, []byte, int) {
		kind, at := z.Next(), line
		raw := bytes.Clone(z.Raw())
		line += bytes.Count(raw, []byte("\n"))
		return kind, raw, at
	}
	for {
		kind, raw, at := next()
		if kind == html.ErrorToken {
			b.put(raw)
			break
		}
		if kind == html.EndTagToken {
			if name, _ := z.TagName(); string(name) == "body" {
				end = len(b.parts)
				b.put(nil)
			}
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			b.put(raw)
			continue
		}
		tag := z.Token()
		if tag.Data != "script" && tag.Data != "style" {
			b.tag(tag, raw, at)
			continue
		}
		// What is in these two is text up to the end tag.
		var text, close []byte
		from := line
		kind, more, _ := next()
		if kind == html.TextToken {
			text = more
			kind, more, _ = next()
		}
		if close = more; kind != html.EndTagToken {
			b.problem(at, "This <%s> is never closed.", tag.Data)
			break
		}
		if tag.Data == "style" {
			b.put(raw)
			b.put([]byte(b.css(string(text), b.name, from)))
			b.put(close)
			continue
		}
		b.script(tag, raw, text, close, at, from)
	}
	if end < 0 {
		end = len(b.parts)
		b.put(nil)
	}
	b.parts[end] = b.late
	if len(b.modules) > 0 {
		b.parts[b.module] = b.join()
	}
	if !b.charset && slices.ContainsFunc(b.parts, func(p []byte) bool { return bytes.ContainsFunc(p, func(r rune) bool { return r > 127 }) }) {
		b.problem(1, `Write <meta charset="utf-8"> first thing in <head>. Without it everything but plain English comes out garbled.`)
	}
}

func attr(tag html.Token, name string) (string, bool) {
	for _, a := range tag.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

func without(tag html.Token, names ...string) html.Token {
	tag.Attr = slices.DeleteFunc(slices.Clone(tag.Attr), func(a html.Attribute) bool { return slices.Contains(names, a.Key) })
	return tag
}

func (b *builder) script(tag html.Token, raw, text, close []byte, line, from int) {
	kind, _ := attr(tag, "type")
	src, given := attr(tag, "src")
	at, path, _ := leads(src)
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "importmap":
		b.problem(line, `Take this import map out. The libraries that come along are found by their names without one, see mywhale page guide. Import files of yours by their paths, as in "./app.js".`)
		return
	case "module":
		b.module = len(b.parts)
		b.put(nil)
		switch {
		case !given:
			b.modules = append(b.modules, module{line: from, text: string(text)})
		case at == outside:
			b.problem(line, "%s", onNetwork(src))
		case at == beside:
			b.modules = append(b.modules, module{line: line, file: b.dirred(path)})
		}
		return
	case "", "text/javascript", "application/javascript":
	default: // data, or a shader
		b.put(raw)
		b.put(text)
		b.put(close)
		return
	}
	if !given {
		b.plain(string(text), b.name, from)
		b.put(raw)
		b.put(text)
		b.put(close)
		return
	}
	if at != beside {
		if at == outside {
			b.problem(line, "%s", onNetwork(src))
		}
		b.put(slices.Concat(raw, text, close))
		return
	}
	file := b.dirred(path)
	code, err := os.ReadFile(file)
	if err != nil {
		b.problem(line, "%s %s.", src, why(err))
		return
	}
	b.plain(string(code), b.rel(file), 1)
	out := slices.Concat([]byte(without(tag, "src", "defer", "async", "integrity", "crossorigin").String()+"\n"), closed(code), []byte("\n</script>"))
	_, deferred := attr(tag, "defer")
	if _, async := attr(tag, "async"); deferred || async {
		b.late = append(append(b.late, out...), '\n') // a script in the page cannot wait for the rest of it
		return
	}
	b.put(out)
}

// closed keeps a script from ending the element it is put in.
func closed(code []byte) []byte {
	for i := 0; ; {
		at := bytes.Index(bytes.ToLower(code[i:]), []byte("</script"))
		if at < 0 {
			return code
		}
		i += at
		code = slices.Concat(code[:i], []byte(`<\/`), code[i+2:])
		i += 3
	}
}

func (b *builder) dirred(path string) string { return from(b.dir, path) }

// rel is what a file is called for the whale.
func (b *builder) rel(file string) string {
	if rel, err := filepath.Rel(b.dir, file); err == nil {
		return filepath.ToSlash(rel)
	}
	return file
}

// loading are the attributes that make a browser load a file, which goes into
// the page as it is.
var loading = map[string][]string{
	"img": {"src"}, "source": {"src"}, "video": {"src", "poster"}, "audio": {"src"}, "track": {"src"}, "input": {"src"},
	"image": {"href", "xlink:href"}, "feimage": {"href", "xlink:href"},
}

func (b *builder) tag(tag html.Token, raw []byte, line int) {
	changed := false
	set := func(i int, value string) { tag.Attr[i].Val, changed = value, true }
	for i, a := range tag.Attr {
		switch {
		case slices.Contains(loading[tag.Data], a.Key):
			if url, ok := b.asset(a.Val, line); ok {
				set(i, url)
			}
		case a.Key == "srcset" || a.Key == "imagesrcset":
			var all []string
			for _, s := range sources(a.Val) {
				if url, ok := b.asset(s.ref, line); ok {
					s.ref = url
				}
				all = append(all, strings.TrimSpace(s.ref+" "+s.size))
			}
			set(i, strings.Join(all, ", "))
		case a.Key == "style" && strings.Contains(a.Val, "url("):
			set(i, b.style(a.Val, line))
		case a.Key == "charset" && tag.Data == "meta", a.Key == "content" && strings.Contains(strings.ToLower(a.Val), "charset="):
			b.charset = true
		}
	}
	switch tag.Data {
	case "base":
		b.problem(line, "Take <base> out. Addresses in the page are read from its own folder.")
	case "iframe", "frame", "embed", "object":
		for _, name := range []string{"src", "data"} {
			if v, _ := attr(tag, name); v != "" && v != "about:blank" {
				b.problem(line, "<%s> shows nothing here. Put what is in %s into the page itself.", tag.Data, short(v))
			}
		}
	case "a", "area":
		v, _ := attr(tag, "href")
		if at, _, _ := leads(v); at == beside {
			b.problem(line, "The link to %s leads nowhere once the page is on its own. Make it a part of this page, or take the link out.", short(v))
		}
	case "link":
		if out, ok := b.link(tag, line); ok {
			b.put(out)
			return
		}
	}
	if changed {
		raw = []byte(tag.String())
	}
	b.put(raw)
}

// asset gives the data: URL of a file, and false when the address is to stay.
func (b *builder) asset(ref string, line int) (string, bool) {
	at, path, fragment := leads(ref)
	switch at {
	case inside:
		return "", false
	case outside:
		b.problem(line, "%s", onNetwork(ref))
		return "", false
	}
	if assets[ext(path)] == "" {
		b.problem(line, "%s is no kind of file that can be put into a page here.", short(ref))
		return "", false
	}
	content, err := os.ReadFile(b.dirred(path))
	if err != nil {
		b.problem(line, "%s %s.", short(ref), why(err))
		return "", false
	}
	url := dataURL(path, content)
	if fragment != "" {
		url += "#" + fragment
	}
	return url, true
}

// link gives what a <link> becomes, and false when it stays.
func (b *builder) link(tag html.Token, line int) ([]byte, bool) {
	rel, _ := attr(tag, "rel")
	href, _ := attr(tag, "href")
	rels := strings.Fields(strings.ToLower(rel))
	at, path, _ := leads(href)
	is := func(names ...string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return slices.Contains(rels, n) })
	}
	switch {
	case !is("stylesheet", "icon", "apple-touch-icon", "mask-icon", "preload", "modulepreload", "prefetch", "preconnect", "dns-prefetch", "manifest"):
		return nil, false
	case at == outside:
		b.problem(line, "%s", onNetwork(href))
	case at == inside:
		return nil, false
	case is("stylesheet"):
		file := b.dirred(path)
		text, err := os.ReadFile(file)
		if err != nil {
			b.problem(line, "%s %s.", href, why(err))
			break
		}
		style := html.Token{Type: html.StartTagToken, Data: "style"}
		if media, ok := attr(tag, "media"); ok {
			style.Attr = []html.Attribute{{Key: "media", Val: media}}
		}
		return []byte(style.String() + "\n" + b.css(string(text), file, 1) + "</style>"), true
	case is("icon", "apple-touch-icon", "mask-icon"):
		if url, ok := b.asset(href, line); ok {
			tag = without(tag, "href")
			tag.Attr = append(tag.Attr, html.Attribute{Key: "href", Val: url})
			return []byte(tag.String()), true
		}
	}
	return nil, true // the rest only says what to load early
}

// style puts the pictures into a style attribute.
func (b *builder) style(value string, line int) string {
	css := b.css("a{"+value+"}", b.name, line)
	from, to := strings.Index(css, "{"), strings.LastIndex(css, "}")
	if from < 0 || to < from {
		return value // there is a problem in it, which is told
	}
	return strings.TrimSpace(css[from+1 : to])
}

// plain looks into a script that is no module and stays as it is.
func (b *builder) plain(code, file string, line int) {
	refs, wrong := importsOf(code, false)
	for _, p := range wrong {
		b.problems = add(b.problems, Problem{file, p.Line + line - 1, p.Text})
	}
	for _, r := range refs {
		b.problems = add(b.problems, Problem{file, r.line + line - 1, fmt.Sprintf(`It imports %s, which only a module can. Write <script type="module"> for it.`, short(r.ref))})
	}
	b.scan(code, file, b.dir, line, false)
}

// scan reads the strings of a script for what it would load by a name.
func (b *builder) scan(code, file, dir string, line int, isModule bool) {
	for _, u := range uses(code) {
		p := Problem{File: file, Line: u.line + line - 1}
		at, path, _ := leads(u.ref)
		switch {
		case at == inside || strings.Contains(u.ref, "://www.w3.org/"):
			continue
		case at == outside && (u.loads || isAsset(path0(u.ref))):
			p.Text = onNetwork(u.ref)
		case at == outside:
			p.Text = short(u.ref) + " is in a script. That is fine for a link to click. The page cannot load anything from there."
			b.notes = add(b.notes, p)
			continue
		case strings.Contains(path, "${"):
			if !u.loads || !isAsset(path) {
				continue
			}
			p.Text = fmt.Sprintf("It puts the names of files together, %s, and such files do not come along. In a <script type=\"module\">, import each of them at the top, as in import one from \"./one.png\", and put them into a list.", short(u.ref))
		case !isAsset(path):
			continue
		default:
			_, err := os.Stat(from(b.dir, path))
			if _, err2 := os.Stat(from(dir, path)); err != nil && err2 != nil {
				if !u.loads {
					continue
				}
				p.Text = fmt.Sprintf("%s %s.", short(u.ref), why(err))
				break
			}
			if media.MatchString(path) && ext(path) != ".json" {
				if !u.loads {
					continue
				}
				p.Text = fmt.Sprintf("It loads %s by its name, which does not come along. Scripts are imported at the top, styles go into a <link>. A worker has to be made of a string, with new Worker(URL.createObjectURL(new Blob([code]))).", short(u.ref))
				break
			}
			p.Text = fmt.Sprintf("It uses %s by its name, but the file does not come along. %s.", short(u.ref), by(path, isModule))
		}
		b.problems = add(b.problems, p)
	}
	if at := computed.FindStringIndex(code); at != nil {
		b.problems = add(b.problems, Problem{file, line + strings.Count(code[:at[0]], "\n"), "It imports a name that is only known once the page runs. Write the name itself."})
	}
}

// path0 is the path in an address on the network.
func path0(ref string) string {
	ref, _, _ = strings.Cut(ref, "#")
	ref, _, _ = strings.Cut(ref, "?")
	return ref
}

// by says how a script gets a file into the page.
func by(path string, isModule bool) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, ".") && !strings.HasPrefix(path, "/") {
		path = "./" + path
	}
	from, _ := json.Marshal(path)
	how := fmt.Sprintf("rite import file from %s at the top of the script and use file, which is its address", from)
	switch {
	case ext(path) == ".json":
		how = fmt.Sprintf("rite import data from %s at the top of the script and use data, without fetch", from)
	case texts[ext(path)]:
		how = fmt.Sprintf("rite import text from %s at the top of the script and use text, without fetch", from)
	}
	if isModule {
		return "W" + how
	}
	return `Make the script a <script type="module">, w` + how
}
