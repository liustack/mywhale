package build

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
	"golang.org/x/net/html"
)

const finished = "the finished page"

// Check reads a finished page and gives what it asks for and does not have in it.
// It knows nothing of how the page was made: any attribute that can load
// something counts, on any element.
func Check(page []byte) []Problem {
	var all []Problem
	line := 1
	say := func(line int, text string, args ...any) {
		all = add(all, Problem{finished, line, fmt.Sprintf(text, args...)})
	}
	refer := func(line int, address string) {
		switch at, _, _ := leads(address); at {
		case outside:
			say(line, "%s", onNetwork(address))
		case beside:
			say(line, "It still asks for %s, which is not in it.", short(address))
		}
	}
	styles := func(line int, css string) {
		refs, _ := asks(css, api.LoaderCSS, false) // a browser passes over what is wrong in it
		for _, r := range refs {
			refer(line+max(r.line, 1)-1, r.ref)
		}
	}
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		kind := z.Next()
		at := line
		line += bytes.Count(z.Raw(), []byte("\n"))
		if kind == html.ErrorToken {
			return all
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag := z.Token()
		for _, a := range tag.Attr {
			switch a.Key {
			case "href", "xlink:href":
				if rel, _ := attr(tag, "rel"); tag.Data != "a" && tag.Data != "area" && !(tag.Data == "link" && harmless(rel)) {
					refer(at, a.Val)
				}
			case "src", "poster", "data", "background":
				if tag.Data != "script" || scripted(tag) {
					refer(at, a.Val)
				}
			case "srcset", "imagesrcset":
				for _, s := range sources(a.Val) {
					refer(at, s.ref)
				}
			case "style":
				styles(at, "a{"+a.Val+"}")
			case "srcdoc":
				for _, p := range Check([]byte(a.Val)) {
					say(at+p.Line-1, "%s", p.Text)
				}
			}
		}
		if tag.Data != "script" && tag.Data != "style" || kind != html.StartTagToken {
			continue
		}
		if z.Next() != html.TextToken {
			line += bytes.Count(z.Raw(), []byte("\n"))
			continue
		}
		text, first := string(z.Raw()), line
		line += strings.Count(text, "\n")
		if tag.Data == "style" {
			styles(first, text)
			continue
		}
		if kind, _ := attr(tag, "type"); kind == "importmap" {
			say(at, "It still has an import map.")
		}
		if !scripted(tag) {
			continue
		}
		module, _ := attr(tag, "type")
		refs, wrong := importsOf(text, module == "module")
		for _, r := range refs {
			say(first+r.line-1, "It still imports %s, which is not in it.", short(r.ref))
		}
		for _, p := range wrong {
			say(first+p.Line-1, "%s", p.Text)
		}
		for _, u := range uses(text) {
			if at, _, _ := leads(u.ref); at == outside && u.loads {
				say(first+u.line-1, "%s", onNetwork(u.ref))
			}
		}
	}
}

// harmless are the kinds of <link> that load nothing.
func harmless(rel string) bool {
	return !slices.ContainsFunc(strings.Fields(strings.ToLower(rel)), func(r string) bool {
		return !slices.Contains([]string{"canonical", "alternate", "author", "license", "help", "me", "bookmark", "next", "prev", "nofollow", "noopener", "noreferrer", "tag"}, r)
	})
}

// scripted says whether a browser runs what is in a <script>.
func scripted(tag html.Token) bool {
	kind, _ := attr(tag, "type")
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "module", "text/javascript", "application/javascript":
		return true
	}
	return false
}
