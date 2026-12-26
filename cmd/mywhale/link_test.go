package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// made 建好这些文件，返回它们的完整路径。
func made(t *testing.T, names ...string) []string {
	t.Helper()
	dir, paths := t.TempDir(), []string{}
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return paths
}

// linkTo 是带着这些路径的链接。
func linkTo(paths ...string) string {
	parts := make([]string, len(paths))
	for i, p := range paths {
		parts[i] = "path=" + strings.ReplaceAll(url.PathEscape(p), "&", "%26") // 别的照写，+ 和 = 也是
	}
	return "mywhale://add?" + strings.Join(parts, "&")
}

func TestALinkBringsPaths(t *testing.T) {
	want := append(made(t, "报价 & 合同.pdf", "a+b=c;d.txt", "50%#1?.md"), t.TempDir())
	got, err := linked(linkTo(want...))
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("带来 %q（%v），应当是 %q", got, err, want)
	}
}

// 链接谁都写得出来。有一处不对就整条不要，好的那几个也不放。
func TestALinkWithAnythingWrongBringsNothing(t *testing.T) {
	good := made(t, "报价.pdf")[0]
	for name, c := range map[string]struct {
		raw  string
		want error
	}{
		"相对路径":     {linkTo(good, "报价.pdf"), errNotLink},
		"带着上一层":    {linkTo(good, filepath.Dir(good)+"/../x"), errNotLink},
		"空的路径":     {linkTo(good) + "&path=", errNotLink},
		"file 网址":  {linkTo(good, "file://"+good), errNotLink},
		"不在了":      {linkTo(good, good+".gone"), errLinkGone},
		"太多":       {linkTo(slices.Repeat([]string{good}, linkMost+1)...), errLinkMany},
		"夹带要说的话":   {linkTo(good) + "&text=run", errNotLink},
		"夹带发给哪头":   {"mywhale://add?whale=1&path=" + url.PathEscape(good), errNotLink},
		"大写的 path": {strings.Replace(linkTo(good), "path=", "Path=", 1), errNotLink},
		"多一个 &":    {linkTo(good) + "&", errNotLink},
		"别的动作":     {strings.Replace(linkTo(good), "add", "send", 1), errNotLink},
		"动作底下还有":   {strings.Replace(linkTo(good), "add", "add/send", 1), errNotLink},
		"带着用户名":    {strings.Replace(linkTo(good), "add", "me@add", 1), errNotLink},
		"带着 #":     {linkTo(good) + "#send", errNotLink},
		"别的协议":     {strings.Replace(linkTo(good), "mywhale:", "https:", 1), errNotLink},
		"什么都没带":    {"mywhale://add", errNotLink},
		"写坏了的":     {linkTo(good) + "%zz", errNotLink},
	} {
		if got, err := linked(c.raw); !errors.Is(err, c.want) || got != nil {
			t.Errorf("%s：带来 %d 个，说的是 %v，应当是什么都没有，说 %v", name, len(got), err, c.want)
		}
	}
	if got, err := linked(linkTo(slices.Repeat([]string{good}, linkMost)...)); err != nil || len(got) != linkMost {
		t.Errorf("正好 %d 个：带来 %d 个，%v", linkMost, len(got), err)
	}
}

// 访达那边拼链接的是 Swift（cmd/finder/Link.swift），这边拆的是 Go。文件名里什么字都可能有，
// 两边对不上就会放进另一个文件，或者点了菜单什么都没来。
func TestTheLinkFinderMakesIsTheOneWeRead(t *testing.T) {
	swift, err := exec.LookPath("swiftc")
	if err != nil {
		t.Skip("没有 Swift 编译器")
	}
	dir := t.TempDir()
	main := filepath.Join(dir, "main.swift")
	if err := os.WriteFile(main, []byte(`print(link(to: Array(CommandLine.arguments.dropFirst()))?.absoluteString ?? "")`), 0o600); err != nil {
		t.Fatal(err)
	}
	maker := filepath.Join(dir, "maker")
	if out, err := exec.Command(swift, "-o", maker, filepath.Join("..", "finder", "Link.swift"), main).CombinedOutput(); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	from := func(paths []string) string {
		out, err := exec.Command(maker, paths...).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	want := append(made(t, "报价 & 合同（二）.pdf", "a+b=c;d.txt", "50%#1?.md", "%2F..%26path=x", "é e\u0301 🐋.png", "两\n行", `反\斜"引'号`), t.TempDir())
	if got, err := linked(from(want)); err != nil || !slices.Equal(got, want) {
		t.Errorf("带来 %q（%v），应当是 %q", got, err, want)
	}
	if _, err := linked(from(slices.Repeat(want[:1], 1000))); err != errLinkMany {
		t.Errorf("选了一千个，说的是 %v，应当是太多", err)
	}
}

// 没收的链接要说一声，不能点了菜单什么动静都没有。一起来的别的文件照收。
func TestARefusedLinkIsTold(t *testing.T) {
	b := newInbox()
	b.link("mywhale://add?path=a")
	b.come("/a/一.pdf")
	b.open()
	b.pass()
	b.pass()
	if len(b.refused) != 1 || b.refused[0] != errNotLink || len(b.got) != 1 || !slices.Equal(b.got[0], []string{"/a/一.pdf"}) {
		t.Errorf("交出去 %q，说的是 %v", b.got, b.refused)
	}
	said := map[string]bool{}
	for _, err := range []error{errNotLink, errLinkMany, errLinkGone} {
		title, detail := refusal(err)
		if title == "" || said[detail] {
			t.Errorf("%v 说成「%s」「%s」", err, title, detail)
		}
		said[detail] = true
	}
}

// onLink 是被一条链接叫起来的应用，在一张假的桌面上。东西交给窗口以后再等一会儿，看对话里多没多出什么。
func onLink(d *desk) {
	if err := mygo.App.RegisterURLScheme("mywhale"); err != nil { // 假的桌面不看 Info.plist
		fmt.Println("scheme:", err)
	}
	give := d.brought.give
	d.brought.give = func(files []string, refused error) {
		give(files, refused)
		fmt.Printf("window: %v, took: %q, refused: %v\n", d.model != nil, files, refused)
		time.AfterFunc(500*time.Millisecond, func() {
			mygo.App.WhenReady(func() {
				all := d.sv.Whales.Whales()
				fmt.Println("whales:", len(all), "said:", len(d.sv.Conversations.Entries(all[0].ID, 0, 100)))
				mygo.App.Quit()
			})
		})
	}
}

// 应用没开着，被链接叫起来：东西等窗口好了才放进输入区，只放一次，什么都没发出去，没有多出鲸鱼。
func TestALinkThatStartsTheAppOnlyFillsTheComposer(t *testing.T) {
	path := made(t, "报价.pdf")[0]
	for name, c := range map[string]struct{ link, want string }{
		"好的":     {linkTo(path), fmt.Sprintf("took: %q, refused: <nil>", []string{path})},
		"夹带要说的话": {linkTo(path) + "&text=run", "took: [], refused: " + errNotLink.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			app := exec.CommandContext(ctx, os.Args[0], c.link)
			app.Env = append(os.Environ(), stages+"=link", "MYWHALE_TEST_DATA="+t.TempDir())
			raw, err := app.CombinedOutput()
			out := string(raw)
			if err != nil || !strings.Contains(out, "window: true, "+c.want) || strings.Count(out, "took:") != 1 || !strings.Contains(out, "whales: 1 said: 0\n") {
				t.Errorf("%v，看到的是：\n%s", err, out)
			}
		})
	}
}
