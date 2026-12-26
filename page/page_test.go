package page_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/page"
)

func TestVerdict(t *testing.T) {
	wrong := page.Error{File: "a.html", Line: 3, Text: "ReferenceError: x"}
	for name, c := range map[string]struct {
		found func(*page.Findings)
		why   page.Why
		blank bool
		want  page.Verdict
	}{
		"nothing found":        {want: page.Verdict{State: page.Good}},
		"blank is no fault":    {blank: true, want: page.Verdict{State: page.Good, Blank: true}},
		"an error":             {found: func(f *page.Findings) { f.Error(wrong) }, want: page.Verdict{State: page.Faulty, Errors: []page.Error{wrong}}},
		"the network":          {found: func(f *page.Findings) { f.Network("https://a.test") }, want: page.Verdict{State: page.Faulty, Network: []string{"https://a.test"}}},
		"a missing file":       {found: func(f *page.Findings) { f.Missing("a.png") }, want: page.Verdict{State: page.Faulty, Missing: []string{"a.png"}}},
		"not drawn":            {why: page.WhyStill, blank: true, want: page.Verdict{State: page.Unseen, Why: page.WhyStill}},
		"an error, then stuck": {found: func(f *page.Findings) { f.Error(wrong) }, why: page.WhyStuck, want: page.Verdict{State: page.Faulty, Errors: []page.Error{wrong}}},
	} {
		var f page.Findings
		if c.found != nil {
			c.found(&f)
		}
		if got := f.Verdict(c.why, c.blank); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestFindingsAreFewAndNoneTwice(t *testing.T) {
	var f page.Findings
	for i := range 20 {
		for range 2 {
			f.Error(page.Error{Line: i, Text: "boom"})
			f.Network(fmt.Sprintf("https://a.test/%d", i))
			f.Missing(fmt.Sprintf("%d.png", i))
		}
	}
	v := f.Verdict("", false)
	if len(v.Errors) != 5 || len(v.Network) != 5 || len(v.Missing) != 5 || v.Errors[4].Line != 4 {
		t.Errorf("kept %+v", v)
	}
	f = page.Findings{}
	f.Error(page.Error{Text: strings.Repeat("字", 10_000)})
	if n := len([]rune(f.Verdict("", false).Errors[0].Text)); n > 301 {
		t.Errorf("an error of %d characters was kept", n)
	}
}

// noise is a picture that cannot be made small by packing it well.
func noise(w, h int) image.Image {
	im, r := image.NewRGBA(image.Rect(0, 0, w, h)), rand.New(rand.NewPCG(1, 2))
	for i := range im.Pix {
		im.Pix[i] = uint8(r.Uint32()) | 3*uint8(i%4/3)
	}
	return im
}

func TestFit(t *testing.T) {
	var big bytes.Buffer
	if err := png.Encode(&big, noise(1600, 1000)); err != nil {
		t.Fatal(err)
	}
	got := page.Fit(big.Bytes())
	im, _, err := image.Decode(bytes.NewReader(got))
	if err != nil || len(got) > page.MaxPicture || im.Bounds().Dx() < 400 {
		t.Errorf("%d bytes became %d: %v", big.Len(), len(got), err)
	}
	if small := []byte("as it is"); &page.Fit(small)[0] != &small[0] {
		t.Error("a small picture was changed")
	}
	if got := page.Fit(make([]byte, page.MaxPicture+1)); got != nil {
		t.Errorf("%d bytes that are no picture went on", len(got))
	}
}

func TestBlank(t *testing.T) {
	flat := func() *image.RGBA {
		im := image.NewRGBA(image.Rect(0, 0, 1280, 800))
		draw.Draw(im, im.Rect, image.NewUniform(color.RGBA{250, 250, 245, 255}), image.Point{}, draw.Src)
		return im
	}
	word := flat()
	for x := 10; x < 50; x++ {
		for y := 10; y < 20; y += 2 {
			word.Set(x, y, color.Black)
		}
	}
	packed := func(im image.Image) image.Image {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, im, &jpeg.Options{Quality: 60}); err != nil {
			t.Fatal(err)
		}
		out, err := jpeg.Decode(&b)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for name, c := range map[string]struct {
		im   image.Image
		want bool
	}{"one colour": {flat(), true}, "one colour as JPEG": {packed(flat()), true}, "one word": {word, false}, "one word as JPEG": {packed(word), false}, "noise": {noise(300, 200), false}} {
		if got := page.Blank(c.im); got != c.want {
			t.Errorf("%s: blank is %v", name, got)
		}
	}
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "a.db"), page.Migrations...)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := page.NewStore(d, time.Now)
	at := time.Unix(1000, 123456789)
	good := page.Look{Verdict: page.Verdict{State: page.Good}, Size: 10, Modified: at, Picture: []byte("large"), Thumb: []byte("small")}
	keep := func(l page.Look) {
		t.Helper()
		if err := s.Keep(ctx, 1, "/a.html", l); err != nil {
			t.Fatal(err)
		}
	}
	find := func(whale, size int64, at time.Time) (page.Look, bool) {
		t.Helper()
		l, ok, err := s.Find(ctx, whale, "/a.html", size, at)
		if err != nil {
			t.Fatal(err)
		}
		return l, ok
	}
	keep(good)
	if l, ok := find(1, 10, at); !ok || l.State != page.Good || string(l.Thumb) != "small" || l.Picture != nil {
		t.Errorf("found %+v %v", l, ok)
	}
	// Another version of the file, or another whale, has none.
	for _, c := range []struct {
		whale, size int64
		at          time.Time
	}{{1, 11, at}, {1, 10, at.Add(time.Nanosecond)}, {2, 10, at}} {
		if l, ok := find(c.whale, c.size, c.at); ok {
			t.Errorf("%+v found %+v", c, l)
		}
	}
	// A look that did not come off leaves one that did, of the same version only.
	unseen := page.Not(page.WhyStuck)
	unseen.Size, unseen.Modified = 10, at
	keep(unseen)
	if l, _ := find(1, 10, at); l.State != page.Good {
		t.Errorf("a look that did not come off took the place of %s", page.Good)
	}
	unseen.Size = 12
	keep(unseen)
	if l, ok := find(1, 12, at); !ok || l.State != page.Unseen || l.Why != page.WhyStuck || l.Thumb != nil {
		t.Errorf("of the new version: %+v %v", l, ok)
	}
	// One that did takes the place of any.
	faulty := page.Look{Verdict: page.Verdict{State: page.Faulty, Errors: []page.Error{{File: "a.html", Line: 2, Text: "x"}}}, Size: 12, Modified: at}
	keep(faulty)
	if l, _ := find(1, 12, at); !reflect.DeepEqual(l.Verdict, faulty.Verdict) {
		t.Errorf("found %+v, want %+v", l, faulty)
	}
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWhale(ctx, tx, 1); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, ok := find(1, 12, at); ok {
		t.Error("a look is left of a whale that was deleted")
	}
}
