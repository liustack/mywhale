// Package page says what came of looking at a web page a whale made, and keeps
// it. Package view does the looking.
package page

import (
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// State is what came of a look at a page.
type State string

const (
	Good   State = "good"
	Faulty State = "faulty"
	// Unseen says nothing of the page, neither good nor bad: see Verdict.Why.
	Unseen State = "unseen"
)

// Why is why a page was not seen.
type Why string

const (
	WhyStill    Why = "still"    // nothing was drawn, as of a computer that sleeps
	WhyStuck    Why = "stuck"    // the page did not answer, as in an endless loop
	WhyGone     Why = "gone"     // its process ended
	WhyLate     Why = "late"     // there was no time left for it
	WhyClosing  Why = "closing"  // the application quits
	WhyChanged  Why = "changed"  // the file changed under the look
	WhyUnread   Why = "unread"   // the file could not be read, or is no page
	WhyOutside  Why = "outside"  // the whale may not read there
	WhyNoViewer Why = "noviewer" // nothing here can show pages
)

// Error is one the page did not catch.
type Error struct {
	File string `json:"file,omitempty"` // relative to the folder of the page
	Line int    `json:"line,omitempty"`
	Text string `json:"text"`
}

// Verdict is what came of a look. Network, Missing and Errors are each the first
// few, and none twice.
type Verdict struct {
	State State `json:"state"`
	Why   Why   `json:"why,omitempty"` // of Unseen
	// Errors, Network and Missing make a page Faulty.
	Errors  []Error  `json:"errors,omitempty"`
	Network []string `json:"network,omitempty"` // what it wanted from outside, and did not get
	Missing []string `json:"missing,omitempty"` // files it asked for and did not get
	// Blank says that both pictures were of one colour. It may be meant, so it is
	// told and does not make a page Faulty.
	Blank bool `json:"blank,omitempty"`
	// Beside says that it got files that lie next to it. When one of those changes,
	// the page does and its file does not.
	Beside bool `json:"beside,omitempty"`
}

// Look is a look at one version of a file.
type Look struct {
	Verdict
	// Size and Modified are of the file that was looked at.
	Size     int64
	Modified time.Time
	Picture  []byte // for the whale, at most MaxPicture, nil without one
	Thumb    []byte // for a card, ThumbWidth wide, nil without one
}

// Not is a look that did not come off.
func Not(why Why) Look { return Look{Verdict: Verdict{State: Unseen, Why: why}} }

const (
	// Width and Height are of the window a page is shown in, in points.
	Width, Height = 1280, 800
	// ThumbWidth is in pixels: the longest side of the picture on a card, twice
	// over for the screens of today (theme.Look).
	ThumbWidth = 640
	// maxFound is how many of each kind a Verdict keeps.
	maxFound = 5
	maxText  = 300
)

// Is says whether a file is a page that can be looked at.
func Is(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".html" || ext == ".htm"
}

// Findings gathers what a page did while it was shown.
type Findings struct{ v Verdict }

func (f *Findings) Error(e Error) {
	e.Text = cut(e.Text)
	if len(f.v.Errors) < maxFound && !slices.Contains(f.v.Errors, e) {
		f.v.Errors = append(f.v.Errors, e)
	}
}

func (f *Findings) Network(what string) { f.v.Network = found(f.v.Network, what) }

// Beside notes that the page got a file that lies next to it.
func (f *Findings) Beside() { f.v.Beside = true }

func (f *Findings) Missing(file string) { f.v.Missing = found(f.v.Missing, file) }

func found(all []string, one string) []string {
	if one = cut(one); len(all) < maxFound && !slices.Contains(all, one) {
		return append(all, one)
	}
	return all
}

func cut(s string) string {
	if r := []rune(s); len(r) > maxText {
		return string(r[:maxText]) + "…"
	}
	return s
}

// Verdict judges a page. What was found holds also when the look was cut short
// by why: a page that fails and then hangs has failed.
func (f *Findings) Verdict(why Why, blank bool) Verdict {
	v := f.v
	switch {
	case len(v.Errors)+len(v.Network)+len(v.Missing) > 0:
		v.State = Faulty
	case why != "":
		return Not(why).Verdict
	default:
		v.State = Good
	}
	v.Blank = blank && why == ""
	return v
}
