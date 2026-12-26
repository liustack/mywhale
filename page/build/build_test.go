package build_test

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/liustack/mywhale/page/build"
	"github.com/liustack/mywhale/whale/workdir"
)

const gif = "GIF89a\x01\x00\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x00;"

var gifURL = "data:image/gif;base64," + base64.StdEncoding.EncodeToString([]byte(gif))

type files map[string]string

// folder puts files into a folder of their own.
func folder(t *testing.T, all files) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range all {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func page(t *testing.T, body string, others files) build.Result {
	t.Helper()
	all := files{"page.html": body}
	for name, text := range others {
		all[name] = text
	}
	return build.Page(filepath.Join(folder(t, all), "page.html"))
}

// whole is a page that has to come out without a problem.
func whole(t *testing.T, body string, others files) string {
	t.Helper()
	r := page(t, body, others)
	if len(r.Problems) > 0 || len(r.Page) == 0 {
		t.Fatalf("%s\nhas problems: %v", body, r.Problems)
	}
	return string(r.Page)
}

func TestWhatThePageUsesIsInIt(t *testing.T) {
	big := "data:image/gif;base64,R0lGODlhAQABAAAAACw="
	for name, c := range map[string]struct {
		body   string
		others files
		want   []string // in this order
		not    []string
	}{
		"nothing to do":             {"<!DOCTYPE html>\n<P  class='a'>hello &amp; <br/>bye", nil, []string{"<!DOCTYPE html>\n<P  class='a'>hello &amp; <br/>bye"}, nil},
		"a picture":                 {`<img alt="a &quot;cat&quot;" src="img/my cat.gif">`, files{"img/my cat.gif": gif}, []string{`src="` + gifURL + `"`}, []string{"my cat"}},
		"a picture, by its address": {`<img src="./my%20cat.gif?v=2">`, files{"my cat.gif": gif}, []string{gifURL}, nil},
		"several sizes":             {`<img srcset="a.gif 1x, ` + big + ` 2x, b.gif 3x">`, files{"a.gif": gif, "b.gif": gif}, []string{`srcset="` + gifURL + ` 1x, ` + big + ` 2x, ` + gifURL + ` 3x"`}, nil},
		"film and sound": {`<video poster="a.gif" src="a.mp4"></video><audio><source src="a.mp3"></audio>`, files{"a.gif": gif, "a.mp4": "x", "a.mp3": "x"},
			[]string{"data:image/gif", "data:video/mp4", "data:audio/mpeg"}, nil},
		"in an svg":         {`<svg viewBox="0 0 1 1"><image href="a.gif"/><use href="#x"/></svg>`, files{"a.gif": gif}, []string{`<svg viewBox="0 0 1 1">`, gifURL, `<use href="#x"/>`}, nil},
		"an icon":           {`<link rel="icon" href="a.gif">`, files{"a.gif": gif}, []string{gifURL}, []string{"a.gif"}},
		"an inline style":   {`<p style="color:red;background:url('a.gif')">x</p>`, files{"a.gif": gif}, []string{"color:", gifURL}, []string{"a{"}},
		"a style":           {`<style>p { background: url(a.gif) }</style>`, files{"a.gif": gif}, []string{gifURL}, []string{"url(a.gif)"}},
		"a style sheet":     {`<link rel="stylesheet" media="print" href="css/a.css">`, files{"css/a.css": `@import "b.css"; p { color: red }`, "css/b.css": `i { background: url(../a.gif) }`, "a.gif": gif}, []string{`<style media="print">`, gifURL, "color: red", "</style>"}, []string{"<link", "@import"}},
		"a font":            {`<style>@font-face { font-family: a; src: url("a.woff2?v=1") format("woff2") }</style>`, files{"a.woff2": "wOF2"}, []string{"data:font/woff2", `format("woff2")`}, nil},
		"a script":          {"<body><script src='a.js'></script><p>after", files{"a.js": `var a = "</script>" // hi`}, []string{"<script>", `var a = "<\/script>" // hi`, "</script>", "<p>after"}, []string{"a.js"}},
		"one that waits":    {"<head><script defer src='a.js'></script></head><body><p>after</p></body></html>", files{"a.js": `one()`}, []string{"<p>after</p>", "<script>\none()", "</body>"}, []string{"defer"}},
		"a module":          {"<script type=module src=js/a.js></script><p>after", files{"js/a.js": `import { b } from "./b.js"; console.log(b)`, "js/b.js": `import c from "../c.json"; export const b = c.n`, "c.json": `{"n": 42}`}, []string{"<script type=\"module\">", "42", "console.log(b)", "</script><p>after"}, []string{"import "}},
		"one without .js":   {"<script type=module>import './a'</script>", files{"a.js": `console.log("here")`}, []string{`console.log("here")`}, nil},
		"a file, imported":  {"<script type=module>import cat from './cat.gif'; import t from './a.txt'; console.log(cat, t)</script>", files{"cat.gif": gif, "a.txt": "a poem"}, []string{gifURL, "a poem"}, nil},
		"a style, imported": {"<script type=module>import './a.css'</script>", files{"a.css": "p { color: red }"}, []string{"<style>", "color: red", "</style><script"}, nil},
		"two modules, once each, in their order": {"<script type=module>import './s.js'; console.log('first')</script><p>x<script type=module>import './s.js'; console.log('second')</script>", files{"s.js": `console.log('shared')`},
			[]string{"<p>x", "shared", "first", "second"}, nil},
		"names of two modules stay apart": {"<script type=module>const a = 1; console.log(a)</script><script type=module>const a = 2; console.log(a)</script>", nil, []string{"a = 1", "log(a)", "a2 = 2", "log(a2)"}, nil},
		"loaded when needed":              {"<script type=module>import('./a.js').then(m => m.go())</script>", files{"a.js": "export const go = () => console.log('went')"}, []string{"went"}, nil},
		"letters of any language":         {`<meta charset="utf-8"><script type=module>document.title = "地球仪"</script>`, nil, []string{`"地球仪"`}, nil},
		"data in a script":                {`<script type="application/json">{"a": "https://example.com/a.png"}</script>`, nil, []string{`https://example.com/a.png`}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := whole(t, c.body, c.others)
			rest := got
			for _, w := range c.want {
				_, after, ok := strings.Cut(rest, w)
				if !ok {
					t.Fatalf("%q is not there, or not in its place:\n%s", w, got)
				}
				rest = after
			}
			for _, n := range c.not {
				if strings.Contains(got, n) {
					t.Errorf("%q is still there:\n%s", n, got)
				}
			}
		})
	}
}

// What cannot be put in is told, with the line it is on and what to do, and there
// is no page.
func TestWhatIsMissingIsTold(t *testing.T) {
	for name, c := range map[string]struct {
		body   string
		others files
		at     string // file and line
		want   string
	}{
		"a library from the web": {"\n<script src=\"https://cdn.jsdelivr.net/npm/three@0.150.0/build/three.min.js\"></script>", nil, "page.html:2", `import * as THREE from "three"`},
		"another library":        {"\n<script src=\"//cdn.example.com/d3.js\"></script>", nil, "page.html:2", "on the network"},
		"a module from the web":  {"<script type=module>\nimport gsap from 'https://esm.sh/gsap'</script>", nil, "page.html:2", "on the network"},
		"an import map":          {"\n\n<script type=\"importmap\">{\"imports\":{\"three\":\"https://unpkg.com/three\"}}</script><script type=module>import 'three'</script>", nil, "page.html:3", "Take this import map out"},
		"a font from the web":    {`<link href="https://fonts.googleapis.com/css2?family=Inter" rel="stylesheet">`, nil, "page.html:1", "system-ui"},
		"a warm up for the web":  {`<link href="https://fonts.gstatic.com" rel="preconnect">`, nil, "page.html:1", "on the network"},
		"an import in a style":   {"<style>\n\n@import 'https://a.example/a.css';</style>", nil, "page.html:3", "on the network"},
		"a picture from the web": {"<style>p {\nbackground: url(https://a.example/a.png) }</style>", nil, "page.html:2", "on the network"},
		"one in a style sheet":   {`<link rel=stylesheet href=a.css>`, files{"a.css": "\np { background: url(//a.example/a.png) }"}, "a.css:2", "on the network"},
		"a video from the web":   {`<video><source src="http://a.example/a.mp4"></video>`, nil, "page.html:1", "on the network"},
		"loaded by a script":     {"<script>\n\nfetch(\"https://api.example.com/v1\")</script>", nil, "page.html:3", "on the network"},
		"loaded by a loader":     {"<script type=module>\nimport * as THREE from 'three'\nnew THREE.TextureLoader().load('https://a.example/earth')</script>", nil, "page.html:3", "on the network"},
		"a picture, by its name": {"<script>const pictures = [\n'https://a.example/earth.jpg']</script>", nil, "page.html:2", "on the network"},
		"a socket":               {"<script>new WebSocket('wss://a.example')</script>", nil, "page.html:1", "on the network"},

		"no such picture":         {"\n<img src=cat.png>", nil, "page.html:2", "cat.png is not there"},
		"no such style":           {"\n<link rel=stylesheet href=a.css>", nil, "page.html:2", "a.css is not there"},
		"in a style, in a folder": {"<link rel=stylesheet href=css/a.css>", files{"css/a.css": "@import './b.css'", "css/b.css": "\np { background: url(gone.png) }"}, "css/b.css:2", "gone.png is not there"},
		"one in a folder":         {"<link rel=stylesheet href=css/a.css>", files{"css/a.css": "\np { background: url(gone.png) }"}, "css/a.css:2", "gone.png is not there"},
		"no such font":            {"\n<link rel=stylesheet href=a.css>", files{"a.css": "\n\n@font-face { src: url(a.woff2) }"}, "a.css:3", "a.woff2 is not there"},
		"no such script":          {"\n<script src=a.js></script>", nil, "page.html:2", "a.js is not there"},
		"no such module":          {"\n<script type=module src=a.js></script>", nil, "page.html:2", "a.js is not there"},
		"no such import":          {"\n<script type=module>\nimport './a.js'</script>", nil, "page.html:3", "./a.js is not there"},
		"none in an import":       {"<script type=module>import './a.js'</script>", files{"a.js": "\nimport './b.js'"}, "a.js:2", "./b.js is not there"},
		"no such thing in it":     {"<script type=module>import { b } from './a.js'; b()</script>", files{"a.js": "export const a = 1"}, "page.html:1", "No matching export"},
		"no such texture":         {"<script type=module>\nimport * as THREE from 'three'\nnew THREE.TextureLoader().load('earth.jpg')</script>", nil, "page.html:3", "earth.jpg is not there"},
		"a kind of file unknown":  {"<script type=module>import './a.tsx'</script>", files{"a.tsx": "x"}, "page.html:1", "plain JavaScript"},

		"a library we do not have": {"\n<script type=module>import gsap from 'gsap'</script>", nil, "page.html:2", "gsap does not come along, only three does"},
		"a path without a dot":     {"<script type=module>import 'a.js'</script>", files{"a.js": ""}, "page.html:1", `write "./a.js"`},
		"an addon we do not have":  {"<script type=module>import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'</script>", nil, "page.html:1", "three/addons/controls/OrbitControls.js"},
		"nothing of that name":     {"<script type=module>\nimport * as THREE from 'three'\nnew THREE.SphereGeometri()</script>", nil, "page.html:3", "SphereGeometri"},

		"a file by its name":       {"<script type=module>\nimg.src = 'cat.gif'</script>", files{"cat.gif": gif}, "page.html:2", `Write import file from "./cat.gif"`},
		"one in a list":            {"<script>const all = ['a.gif',\n'b.gif']</script>", files{"b.gif": gif}, "page.html:2", `Make the script a <script type="module">, write import file from "./b.gif"`},
		"data by its name":         {"<script type=module>const d = await (await fetch('d.json')).json()</script>", files{"d.json": "{}"}, "page.html:1", `import data from "./d.json"`},
		"in HTML in a script":      {"<script>\nb.innerHTML = `<p>\n<img src=\"cat.gif\">`</script>", files{"cat.gif": gif}, "page.html:3", "uses cat.gif by its name"},
		"in a style in a script":   {"<script>b.style.background = 'url(cat.gif) no-repeat'</script>", files{"cat.gif": gif}, "page.html:1", "uses cat.gif by its name"},
		"in a file, by its own":    {"<script type=module src=js/a.js></script>", files{"js/a.js": "\nloader.load('t.gif')", "js/t.gif": gif}, "js/a.js:2", "uses t.gif by its name"},
		"a name put together":      {"<script>img.src = `cards/${i}.png`</script>", files{"cards/1.png": gif}, "page.html:1", "puts the names of files together"},
		"a worker":                 {"<script>new Worker('w.js')</script>", files{"w.js": ""}, "page.html:1", "A worker has to be made of a string"},
		"import of a computed one": {"<script type=module>\nconst m = await import(name)</script>", nil, "page.html:2", "only known once the page runs"},

		// What only the look at the finished page sees.
		"a drawing from a file":   {"\n<svg><use href=\"icons.svg#a\"/></svg>", files{"icons.svg": ""}, "the finished page:2", "still asks for icons.svg"},
		"a page inside of a page": {`<iframe srcdoc="<img src='//a.example/a.png'>"></iframe>`, nil, "the finished page:1", "on the network"},

		"import in a plain script": {"<script>\nimport './a.js'</script>", files{"a.js": ""}, "page.html:2", `<script type="module">`},
		"later in a plain script":  {"<script src=a.js></script>", files{"a.js": "\nimport('./b.js')", "b.js": ""}, "a.js:2", `<script type="module">`},
		"a mistake in a script":    {"<script>\nlet a = ;</script>", nil, "page.html:2", "Unexpected"},
		"a mistake in a module":    {"\n<script type=module>\n\nlet a = ;</script>", nil, "page.html:4", "Unexpected"},
		"a script without an end":  {"\n<script>let a = 1", nil, "page.html:2", "never closed"},
		"another page inside":      {`<iframe src="b.html"></iframe>`, files{"b.html": ""}, "page.html:1", "<iframe> shows nothing"},
		"a link to another page":   {`<a href="b.html">b</a>`, files{"b.html": ""}, "page.html:1", "leads nowhere"},
		"a base":                   {`<base href="/x/">`, nil, "page.html:1", "Take <base> out"},
		"no word of its letters":   {"<p>你好", nil, "page.html:1", `<meta charset="utf-8">`},
	} {
		t.Run(name, func(t *testing.T) {
			r := page(t, c.body, c.others)
			if r.Page != nil || len(r.Problems) == 0 {
				t.Fatalf("built all the same:\n%s", r.Page)
			}
			p := r.Problems[0]
			if at := fmt.Sprintf("%s:%d", p.File, p.Line); at != c.at || !strings.Contains(p.Text, c.want) {
				t.Errorf("told %s, want %q at %s", p, c.want, c.at)
			}
			if len(r.Problems) > 1 {
				t.Errorf("more than one: %v", r.Problems)
			}
		})
	}
}

func TestWhatMayBeMeantIsNoProblem(t *testing.T) {
	for name, body := range map[string]string{
		"a link":              `<a href="https://example.com/a.png">there</a> <a href="#x">here</a> <a href="mailto:a@example.com">me</a>`,
		"a namespace":         `<svg xmlns="http://www.w3.org/2000/svg"></svg><script>document.createElementNS("http://www.w3.org/2000/svg", "svg")</script>`,
		"in a comment":        "<!-- <script src='https://a.example/a.js'></script> --><script>// see https://a.example/a.js\n/* fetch('https://a.example') */</script>",
		"a name to save as":   `<script>a.download = "globe.png"</script>`,
		"a pattern":           `<script>const a = /["'\/]https:/.test(b), c = 4 / 2, d = "x" // "https://a.example/a.png"</script>`,
		"a query":             `<script>matchMedia("(prefers-color-scheme: dark)"); load("config")</script>`,
		"where it comes from": `<link rel="canonical" href="https://example.com/"><meta property="og:image" content="https://example.com/a.png">`,
		"made in the page":    `<script>img.src = URL.createObjectURL(b); fetch("data:,x"); new Worker(URL.createObjectURL(new Blob(["1"])))</script>`,
	} {
		if r := page(t, body, nil); len(r.Problems)+len(r.Notes) > 0 {
			t.Errorf("%s: %v %v", name, r.Problems, r.Notes)
		}
	}
	r := page(t, "<script>\nbutton.onclick = () => window.open('https://example.com/shop')</script>", nil)
	if len(r.Problems) > 0 || len(r.Notes) != 1 || r.Notes[0].Line != 2 || !strings.Contains(r.Notes[0].Text, "https://example.com/shop") {
		t.Errorf("a link in a script: %v, noted %v", r.Problems, r.Notes)
	}
}

func TestThreeComesAlong(t *testing.T) {
	r := page(t, "<script type=module>import * as THREE from 'three'; console.log(new THREE.Scene())</script>", nil)
	if len(r.Problems) > 0 || len(r.Libraries) != 1 || r.Libraries[0] != "three "+build.ThreeVersion {
		t.Fatalf("%v, with %v", r.Problems, r.Libraries)
	}
	if !strings.Contains(string(r.Page), "Three.js Authors") {
		t.Error("the notice of its authors is gone")
	}
	if n := len(r.Page); n < 100_000 || n > 1_500_000 {
		t.Errorf("the page has %d bytes", n)
	}
	if r := page(t, "<p>no library", nil); len(r.Libraries) > 0 {
		t.Errorf("a page without one has %v", r.Libraries)
	}
	code, err := os.ReadFile("lib/three/three.core.js")
	if err != nil {
		t.Fatal(err)
	}
	if v := regexp.MustCompile(`REVISION = '(\d+)'`).FindSubmatch(code); v == nil || !strings.HasPrefix(build.ThreeVersion, "0."+string(v[1])+".") {
		t.Errorf("the files are of revision %s, and we say %s", v, build.ThreeVersion)
	}
}

func TestEverythingInTheGuideBuilds(t *testing.T) {
	guide := build.Guide()
	if strings.Contains(guide, "{{") {
		t.Error("something was not filled in")
	}
	if len(build.Examples()) == 0 {
		t.Fatal("there are no examples")
	}
	for name, text := range build.Examples() {
		if r := page(t, text, nil); len(r.Problems)+len(r.Notes) > 0 {
			t.Errorf("%s: %v %v", name, r.Problems, r.Notes)
		}
	}
	addons := regexp.MustCompile(`(?m)^ +import \{ (.+) \} from "three/addons/.+";`).FindAllStringSubmatch(guide, -1)
	if len(addons) < 5 {
		t.Fatalf("the guide names only %d addons", len(addons))
	}
	for _, a := range addons {
		whole(t, "<script type=module>"+a[0]+" console.log("+a[1]+")</script>", nil)
	}
	for _, line := range []string{`import cat from "./cat.png";`, `import rows from "./rows.json";`, `import text from "./poem.txt";`} {
		if !strings.Contains(guide, line) {
			t.Errorf("the guide does not say %s", line)
		}
		whole(t, "<script type=module>"+line+"</script>", files{"cat.png": "x", "rows.json": "[]", "poem.txt": "x"})
	}
}

// The look at the finished page does not trust what made it.
func TestAPageThatIsNotWholeIsSeen(t *testing.T) {
	for body, want := range map[string]string{
		`<p><img src="cat.png">`:                                         "cat.png",
		`<img srcset="data:,x 1x, cat.png 2x">`:                          "cat.png",
		`<script src="https://a.example/a.js"></script>`:                 "on the network",
		"<script type=module>\nimport 'three'</script>":                  "three",
		"<script type=module>import a from './a.js'</script>":            "./a.js",
		`<script type="importmap">{}</script>`:                           "import map",
		`<style>p { background: url(a.png) }</style>`:                    "a.png",
		`<style>@import "https://a.example/a.css";</style>`:              "on the network",
		`<p style="background: url(//a.example/a.png)">`:                 "on the network",
		`<link rel="stylesheet" href="a.css">`:                           "a.css",
		`<svg><use xlink:href="a.svg#b"/></svg>`:                         "a.svg",
		`<object data="a.pdf"></object>`:                                 "a.pdf",
		`<iframe srcdoc="<img src='https://a.example/a.png'>"></iframe>`: "on the network",
		`<body background="a.png">`:                                      "a.png",
		`<script>fetch("https://a.example")</script>`:                    "on the network",
		`<script>let a = ;</script>`:                                     "Unexpected",
	} {
		if got := build.Check([]byte(body)); len(got) != 1 || !strings.Contains(got[0].Text, want) {
			t.Errorf("%s\ngives %v, want one with %q", body, got, want)
		}
	}
	if got := build.Check([]byte(`<!doctype html><a href="https://a.example">a</a><img src="data:,x"><script type=module>import "data:text/javascript,1"</script>`)); len(got) > 0 {
		t.Errorf("a whole page: %v", got)
	}
}

func TestTheFileIsMade(t *testing.T) {
	dir := folder(t, files{"page.html": "<h1>hello</h1><img src=a.gif>", "a.gif": gif, "out/old.html": "old"})
	own := workdir.Dir(dir)
	for _, name := range []string{"out/new.html", "out/old.html"} {
		said, ok := build.File(filepath.Join(dir, "page.html"), filepath.Join(dir, name), own)
		got, err := os.ReadFile(filepath.Join(dir, name))
		if !ok || err != nil || !strings.Contains(string(got), gifURL) {
			t.Errorf("%s: %s\n%v, holds %q", name, said, err, got)
		}
		for _, w := range []string{filepath.Join(dir, name), "1 KB", "page_check"} {
			if !strings.Contains(said, w) {
				t.Errorf("it does not say %q:\n%s", w, said)
			}
		}
	}
	left, err := filepath.Glob(filepath.Join(dir, "out", ".*"))
	if err != nil || len(left) > 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

func TestNothingIsWrittenWhenItIsNotRight(t *testing.T) {
	root := folder(t, files{
		"work/page.html": "<h1>hello</h1>", "work/bad.html": "<img src=gone.png>", "work/old.html": "old", "work/a.txt": "x", "work/dir.html/x": "x",
		"out/a.html": "of somebody else",
	})
	work := filepath.Join(root, "work")
	for to, at := range map[string]string{filepath.Join(root, "out"): "way-out", filepath.Join(root, "out", "a.html"): "link.html", filepath.Join(work, "page.html"): "same.html"} {
		if err := os.Symlink(to, filepath.Join(work, at)); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct{ from, to, want string }{
		"a problem in the page":  {"bad.html", "old.html", "gone.png is not there"},
		"outside":                {"page.html", "../out/a.html", "outside of your working folder"},
		"outside, a new one":     {"page.html", "../new.html", "outside of your working folder"},
		"outside through a link": {"page.html", "way-out/new.html", "outside of your working folder"},
		"onto a link outside":    {"page.html", "link.html", "outside of your working folder"},
		"onto itself":            {"page.html", "page.html", "is the page itself"},
		"onto itself, by a link": {"page.html", "same.html", "is the page itself"},
		"no such page":           {"gone.html", "new.html", "is not there"},
		"no such folder":         {"page.html", "gone/new.html", "Make it first"},
		"onto a folder":          {"page.html", "dir.html", "is a folder"},
		"no page to make":        {"page.html", "new.txt", "no .html file"},
		"no page to make it of":  {"a.txt", "new.html", "no .html file"},
	} {
		before := listed(t, root)
		said, ok := build.File(filepath.Join(work, c.from), work+"/"+c.to, workdir.Dir(work))
		if ok || !strings.Contains(said, c.want) || !strings.HasPrefix(said, "Not built, nothing was written.") {
			t.Errorf("%s: %v, %s", name, ok, said)
		}
		if after := listed(t, root); after != before {
			t.Errorf("%s changed the files, from\n%s\nto\n%s", name, before, after)
		}
	}
}

func listed(t *testing.T, root string) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		text, err := os.ReadFile(path)
		fmt.Fprintf(&all, "%s: %s\n", path, text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}
