package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/whale"
)

// Spot is a place the user points at as they write: a passage of a text, a
// region of a picture or of a page, or a passage of what a whale said.
type Spot struct {
	// Path is the file, empty for a passage of Message.
	Path    string `json:"path,omitempty"`
	Message int64  `json:"message,omitempty"`
	// Quote is the passage as the file has it, At how many bytes into it.
	Quote string `json:"quote,omitempty"`
	At    int    `json:"at,omitempty"`
	// Shown is the passage as the user read it, empty when that is Quote.
	Shown string `json:"shown,omitempty"`
	// Columns are those of a table the user chose cells of, by their titles,
	// when Quote is whole rows of it.
	Columns []string `json:"columns,omitempty"`
	// Line and Last are the lines the passage begins and ends on, from 1, and
	// Char and LastChar the characters of it there. Sending works them out.
	Line     int `json:"line,omitempty"`
	Last     int `json:"last,omitempty"`
	Char     int `json:"char,omitempty"`
	LastChar int `json:"last_char,omitempty"`
	// Region is set for one of a picture or of a page, which has no Quote.
	Region *Region `json:"region,omitempty"`

	// What the passage is found again by when the file changed: the lines it
	// stands in, how far into them, and whether no others read the same.
	lines string
	into  int
	alone bool
}

// Region is a part of a picture, in pixels of the original, or of a page, in
// points, from the top left. One of no size is the point at X and Y.
type Region struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	W      int `json:"w"`
	H      int `json:"h"`
	Width  int `json:"width"` // of the whole
	Height int `json:"height"`
	Page   int `json:"page,omitempty"` // from 1, 0 for a picture
	// Crop is a picture of the region alone, or of what is around the point.
	Crop Attachment `json:"crop"`
	// Size and Changed are the file's as the region was marked.
	Size    int64     `json:"size"`
	Changed time.Time `json:"changed"`
}

// QuoteLimit is how long a passage may be, in bytes. Who means more of a file
// than that means the file.
const QuoteLimit = 64 << 10

// SpotWhy says why a spot was refused.
type SpotWhy string

const (
	SpotGone    SpotWhy = "gone"     // the passage is no longer there, or nobody can tell which one it was
	SpotChanged SpotWhy = "changed"  // the picture or the document changed since it was marked
	SpotNoFile  SpotWhy = "no_file"  // the file cannot be read any more
	SpotTooLong SpotWhy = "too_long" // see QuoteLimit
)

// SpotsError refuses a message for the spots in it that no longer are what the
// user saw. Nothing was sent.
type SpotsError struct {
	Why map[int]SpotWhy // by where the spot stands in Outgoing.Spots
}

func (e *SpotsError) Error() string {
	return fmt.Sprintf("engine: these spots cannot be sent: %v", e.Why)
}

// PassageAt is the spot of the bytes from from up to to of a text file, whose
// text the user has in front of them.
func PassageAt(path, text string, from, to int) Spot {
	s := Spot{Path: path, Quote: text[from:to], At: from}
	first, end := linesAround(text, from, to)
	s.lines, s.into = text[first:end], from-first
	s.alone = timesOf(text, s.lines) == 1
	return s
}

// linesAround gives where the lines a passage stands in begin and end.
func linesAround(text string, from, to int) (first, end int) {
	first, end = strings.LastIndexByte(text[:from], '\n')+1, len(text)
	if i := strings.IndexByte(text[to:], '\n'); i >= 0 {
		end = to + i
	}
	return first, end
}

// timesOf counts, up to 2, how often lines stand in a text as whole lines.
func timesOf(text, lines string) (n int) {
	for from := 0; n < 2; n++ {
		i := lineIndex(text, lines, from)
		if i < 0 {
			break
		}
		from = i + 1
	}
	return n
}

// lineIndex is where lines stand in a text as whole lines, at from or after it,
// or -1.
func lineIndex(text, lines string, from int) int {
	for from <= len(text) {
		i := strings.Index(text[from:], lines)
		if i < 0 {
			return -1
		}
		i += from
		if first, end := linesAround(text, i, i+len(lines)); first == i && end == i+len(lines) {
			return i
		}
		from = i + 1
	}
	return -1
}

// spotReadLimit is how much of a file is read to find a passage again. The app
// shows no more than the start of a larger one.
const spotReadLimit = 32 << 20

// spotsNow looks at the files the user points into as they are now, and gives
// the spots with their lines, or a SpotsError.
func (e *Engine) spotsNow(whaleID int64, all []Spot) ([]Spot, error) {
	out := slices.Clone(all)
	why := map[int]SpotWhy{}
	for i := range out {
		s := &out[i]
		var w SpotWhy
		var err error
		switch {
		case len(s.Quote) > QuoteLimit:
			w = SpotTooLong
		case s.Path == "":
			w, err = e.saidNow(whaleID, *s)
		case s.Region != nil:
			w = s.Region.now(s.Path)
		default:
			w = s.now()
		}
		if err != nil {
			return nil, err
		}
		if w != "" {
			why[i] = w
		}
	}
	if len(why) > 0 {
		return nil, &SpotsError{Why: why}
	}
	return out, nil
}

// saidNow checks that a passage is of what the whale said to the user, which
// never changes.
func (e *Engine) saidNow(whaleID int64, s Spot) (SpotWhy, error) {
	m, err := e.whales.Message(e.ctx, s.Message)
	switch {
	case errors.Is(err, whale.ErrMessageNotFound):
		return SpotGone, nil
	case err != nil:
		return "", err
	case m.WhaleID != whaleID || m.Kind != whale.KindWhale || s.Quote == "":
		return SpotGone, nil
	}
	return "", nil
}

func (r *Region) now(path string) SpotWhy {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return SpotNoFile
	case info.Size() != r.Size || !info.ModTime().Equal(r.Changed):
		return SpotChanged
	}
	return ""
}

// now finds the passage in the file as it is: where it was, or, when its lines
// moved, where they stand now, if there never was another place they could be.
func (s *Spot) now() SpotWhy {
	f, err := os.Open(s.Path)
	if err != nil {
		return SpotNoFile
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, spotReadLimit))
	if err != nil {
		return SpotNoFile
	}
	text := string(b)
	if !s.stands(text) {
		if !s.alone || timesOf(text, s.lines) != 1 {
			return SpotGone
		}
		s.At = lineIndex(text, s.lines, 0) + s.into
	}
	s.count(text)
	return ""
}

// stands reports whether the passage is where it was, in the lines it was in.
func (s *Spot) stands(text string) bool {
	from, to := s.At, s.At+len(s.Quote)
	if strings.TrimSpace(s.Quote) == "" || to > len(text) || text[from:to] != s.Quote {
		return false
	}
	first, end := linesAround(text, from, to)
	return text[first:end] == s.lines
}

// count works out the lines and the characters of the passage.
func (s *Spot) count(text string) {
	end := s.At + len(s.Quote)
	last := s.At + len(strings.TrimRight(s.Quote, "\r\n")) // a line's end is of that line, not of the next
	s.Line = strings.Count(text[:s.At], "\n") + 1
	s.Last = s.Line + strings.Count(text[s.At:last], "\n")
	inLine := func(at int) int {
		return utf8.RuneCountInString(text[strings.LastIndexByte(text[:at], '\n')+1 : at])
	}
	s.Char, s.LastChar = inLine(s.At)+1, inLine(min(last, end))
}

// userData is what a message of the user is stored with besides its words.
type userData struct {
	Spots []Spot `json:"spots,omitempty"`
	// Keeps is up to where in the chat it was done as they want it from now on,
	// see KeepWay.
	Keeps int64 `json:"keeps,omitempty"`
	// Card is the forward the user wrote this on the card of, see ReplyOnCard.
	Card int64 `json:"card,omitempty"`
	// NewGoal says that the user wrote it for a new goal, see Outgoing.NewGoal.
	NewGoal bool `json:"new_goal,omitempty"`
}

func (d userData) raw() json.RawMessage {
	if len(d.Spots) == 0 && d.Keeps == 0 && d.Card == 0 && !d.NewGoal {
		return nil
	}
	b, err := json.Marshal(d)
	if err != nil {
		panic(err) // only strings and numbers
	}
	return b
}

// userDataOf reads what a message of the user is stored with, nothing for any
// other.
func userDataOf(m whale.Message) (d userData, err error) {
	if m.Kind != whale.KindUser || len(m.Data) == 0 {
		return d, nil
	}
	return d, json.Unmarshal(m.Data, &d)
}

// spotsOf reads the spots of a stored message.
func spotsOf(m whale.Message) ([]Spot, error) {
	d, err := userDataOf(m)
	return d.Spots, err
}

// cropsOf are the pictures of the regions, which go along with the message.
func cropsOf(all []Spot) []Attachment {
	var out []Attachment
	for _, s := range all {
		if s.Region != nil && s.Region.Crop.Path != "" && s.Region.Crop.Size <= UploadLimit {
			out = append(out, s.Region.Crop)
		}
	}
	return out
}

// quoteText is how much of a passage a whale is given word for word, in
// characters, from its start and from its end.
const (
	quoteStart = 3000
	quoteEnd   = 1000
)

// spotsText tells a whale or a task what the user pointed at. as is what they
// wrote as they did, and who said what a passage of Message is from. It is empty
// for no spots.
func spotsText(as, who string, all []Spot) string {
	if len(all) == 0 {
		return ""
	}
	return fmt.Sprintf("The user pointed at these places as they wrote %s. Words such as this, here or this number mean them, in this order. If they ask for a change, make it there and leave the rest of the file as it is, unless they say otherwise. A passage is word for word as it was then, without the > in front:", as) + spotList(who, all)
}

// spotList is a line for each spot, with its passage under it.
func spotList(who string, all []Spot) string {
	var b strings.Builder
	for i, s := range all {
		fmt.Fprintf(&b, "\n%d. %s", i+1, s.text(who))
	}
	return b.String()
}

func (s Spot) text(who string) string {
	if s.Path == "" {
		return "in what " + who + " said:\n" + quoted(s.Quote)
	}
	where := pathText(s.Path)
	if r := s.Region; r != nil {
		return where + ", " + r.text()
	}
	switch {
	case s.Line != s.Last:
		where += fmt.Sprintf(", lines %d to %d", s.Line, s.Last)
	case s.Char == s.LastChar:
		where += fmt.Sprintf(", line %d, character %d", s.Line, s.Char)
	default:
		where += fmt.Sprintf(", line %d, characters %d to %d", s.Line, s.Char, s.LastChar)
	}
	if len(s.Columns) > 0 {
		names := make([]string, len(s.Columns))
		for i, c := range s.Columns {
			names[i] = fmt.Sprintf("%q", c)
		}
		where += ", of these rows only what is under " + strings.Join(names, ", ")
	}
	q := []rune(s.Quote)
	if over := len(q) - quoteStart - quoteEnd; over > 0 {
		return fmt.Sprintf("%s. It begins:\n%s\n%d characters are left out here, read them in the file. It ends:\n%s", where, quoted(string(q[:quoteStart])), over, quoted(string(q[len(q)-quoteEnd:])))
	}
	return where + ":\n" + quoted(s.Quote)
}

func (r *Region) text() string {
	var b strings.Builder
	unit, whole := "pixels", "picture"
	if r.Page > 0 {
		unit, whole = "points", "page"
		fmt.Fprintf(&b, "page %d, ", r.Page)
	}
	crop := "it alone"
	if r.W == 0 && r.H == 0 {
		fmt.Fprintf(&b, "the point %d from the left and %d from the top", r.X, r.Y)
		crop = "what is around it"
	} else {
		fmt.Fprintf(&b, "the region %d wide and %d high whose top left corner is %d from the left and %d from the top", r.W, r.H, r.X, r.Y)
	}
	fmt.Fprintf(&b, ", in %s of the %s, which is %d by %d.", unit, whole, r.Width, r.Height)
	if r.Crop.Path != "" {
		fmt.Fprintf(&b, " A picture of %s is at %s", crop, pathText(r.Crop.Path))
	}
	return b.String()
}
