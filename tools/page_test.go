package tools_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/tools"
)

var broken = tools.PageLook{
	Path:    "/a/cube.html",
	Errors:  []tools.PageError{{File: "cube.html", Line: 12, Text: "ReferenceError: Can't find variable: THREE"}, {Text: "nope."}},
	Network: []string{"https://cdn.test/three.js"}, Missing: []string{"wood.png"},
}

func TestPageCheck(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	in := args{"path": "/a/cube.html", "task_id": 3}
	picture := append([]byte("\xff\xd8\xff"), "a JPEG"...)
	for name, c := range map[string]struct {
		look tools.PageLook
		want []string
	}{
		"good":     {tools.PageLook{Picture: picture}, []string{"No errors", "Look at the picture", "Unless it shows the page broken", "hand it over with present now", "afterwards", "read your code"}},
		"blank":    {tools.PageLook{Picture: picture, Blank: true}, []string{"No errors, but the picture is all of one colour"}},
		"beside":   {tools.PageLook{Picture: picture, Beside: true}, []string{"No errors", "It uses files that lie next to it", "into one file with the terminal command mywhale page build", "Look at the picture", "hand it over with present now"}},
		"not seen": {tools.PageLook{Unseen: "it did not answer in time."}, []string{"not seen this time: it did not answer in time.", "neither that it works nor that it does not"}},
		"broken": {broken, []string{"has problems", "\n- cube.html, line 12: ReferenceError: Can't find variable: THREE. Nothing caught this.", "\n- somewhere in the page: nope. Nothing",
			"\n- It wants https://cdn.test/three.js from the network", "\n- It asks for the file wood.png"}},
	} {
		e.fake.page = c.look
		r, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "page_check", Arguments: in})
		if err != nil || r.IsError {
			t.Fatalf("%s: %v %+v", name, err, r)
		}
		text := r.Content[0].(*mcp.TextContent).Text
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q, want %q in it", name, text, want)
			}
		}
		if c.look.Picture == nil {
			if len(r.Content) != 1 {
				t.Errorf("%s: %d parts, want no picture", name, len(r.Content))
			}
			continue
		}
		if im, ok := r.Content[1].(*mcp.ImageContent); !ok || im.MIMEType != "image/jpeg" || !bytes.Equal(im.Data, picture) {
			t.Errorf("%s: the picture came as %+v", name, r.Content[1])
		}
	}
	if last := e.fake.calls[len(e.fake.calls)-1]; last.Caller != (tools.Caller{WhaleID: 1, TaskID: 3}) {
		t.Errorf("called by %+v", last.Caller)
	}
	e.rejects(s,
		bad{"page_check", args{}, "path is required"},
		bad{"page_check", args{"path": "cube.html"}, "must be an absolute path"},
	)
}

// The whale hears of each page it hands over, and is never told that one works
// that nobody has seen.
func TestPresentTellsOfPages(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.fake.pages = []tools.PageLook{{Path: "/a/good.html"}, {Path: "/a/blank.html", Blank: true}, {Path: "/a/two.html", Beside: true}, {Path: "/a/slow.html", Unseen: "there was no time left for it."}, broken}
	answer, refused := invoke(t, s, "present", args{"paths": []string{"/a/good.html"}, "note": "n"})
	for _, want := range []string{
		"Shown to the user as file cards.\nThe app opened /a/good.html: no errors.\n",
		"/a/blank.html: no errors, but all of it is one colour",
		"opened /a/two.html: no errors. It uses files that lie next to it",
		"did not get to see /a/slow.html: there was no time left for it. That says neither",
		"opened /a/cube.html, and it has problems. Fix them and hand it over again:\n- cube.html, line 12",
	} {
		if refused || !strings.Contains(answer, want) {
			t.Errorf("refused %v: %s\nwant %q in it", refused, answer, want)
		}
	}
	e.fake.pages = nil
	if answer, _ := invoke(t, s, "present", args{"paths": []string{"/a/b.pdf"}, "note": "n"}); answer != "Shown to the user as file cards." {
		t.Errorf("without a page: %q", answer)
	}
}
