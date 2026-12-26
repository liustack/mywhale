//go:build page

package view

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/liustack/mywhale/page"
	"github.com/liustack/mywhale/page/build"
)

// What mywhale page build makes is opened for real: first the examples whales
// learn from, then every way of putting something in that it knows.

func built(t *testing.T, files map[string]string) page.Look {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := build.Page(filepath.Join(dir, "page.html"))
	if len(r.Problems) > 0 {
		t.Fatalf("not built: %v", r.Problems)
	}
	out := filepath.Join(t.TempDir(), "finished.html") // with nothing next to it
	if err := os.WriteFile(out, r.Page, 0o644); err != nil {
		t.Fatal(err)
	}
	l := look(t, out)
	if keep := os.Getenv("PAGE_KEEP"); keep != "" {
		os.WriteFile(filepath.Join(keep, filepath.Base(t.Name())+".jpg"), l.Picture, 0o644)
	}
	if !reflect.DeepEqual(l.Verdict, page.Verdict{State: page.Good}) {
		t.Errorf("%+v", l.Verdict)
	}
	return l
}

func TestBuiltExamples(t *testing.T) {
	for name, text := range build.Examples() {
		t.Run(name, func(t *testing.T) { built(t, map[string]string{"page.html": text}) })
	}
}

// Every part puts a green square in its place, over a red one.
func TestBuiltParts(t *testing.T) {
	const square = `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="100" height="100" fill="#0a0"/></svg>`
	l := built(t, map[string]string{
		"page.html": `<!doctype html><meta charset="utf-8"><title>x</title>
<link rel="stylesheet" href="a.css">
<script defer src="waits.js"></script>
<script src="plain.js"></script>
<body><div><i><img src="a.svg"></i><i id="style" style="background: url(a.svg)"></i><i id="css"></i><i id="plain"></i><i id="waits"></i><i id="module"></i><i id="picture"></i><i id="fetched"></i><i id="later"></i><i id="three"></i></div>
<script>document.getElementById("plain").style.background = plain()</script>
<script type="module">
import { green } from "./deep.js";
import address from "./a.svg";
import * as THREE from "three";
const $ = id => document.getElementById(id);
$("module").style.background = green.value;
const image = new Image();
image.src = address;
await image.decode();
$("picture").append(image);
$("fetched").innerHTML = await (await fetch(address)).text();
$("three").style.background = "#" + new THREE.Color(0, 0.4, 0).getHexString();
</script>
<script type="module">import("./later.js").then(m => m.go())</script>`,
		"a.svg":    square,
		"a.css":    "@import 'b.css'; i { display: inline-block; width: 100px; height: 100px; vertical-align: top; background: red }",
		"b.css":    "#css { background: url(a.svg) !important } div { width: 1100px; font-size: 0 }",
		"plain.js": `const end = "</script>"; function plain() { return end.length == 9 ? "#0a0" : "red" } // not the end: </script>`,
		"waits.js": `document.getElementById("waits").style.background = "#0a0"`,
		"deep.js":  `import data from "./data.json"; export const green = { value: data.green }`, "data.json": `{"green": "#0a0"}`,
		"later.js": `export const go = () => document.getElementById("later").style.background = "#0a0"`,
	})
	im, _, err := image.Decode(bytes.NewReader(l.Picture))
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"<img>", "style attribute", "style sheet", "plain script", "deferred script", "module", "picture of a module", "fetched picture", "import()", "three"} {
		r, g, _, _ := im.At(8+100*i+50, 8+50).RGBA()
		if r>>8 > 60 || g>>8 < 90 {
			t.Errorf("%s did not get in, the place of it is %d red and %d green", name, r>>8, g>>8)
		}
	}
}
