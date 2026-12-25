// Package scene says what both sides of the parity bench draw: the same
// components, with the same words, in the same places. The gallery draws it
// with mygo, the reference with the system's own controls.
package scene

import "fmt"

// Cell is one component. X, Y, W and H are the box it gets, in points from
// the top left of the window's content. The component sits at the box's top
// left, at its own size unless it fills.
type Cell struct {
	ID   string  `json:"id"`
	Kind string  `json:"kind"`
	X    float32 `json:"x"`
	Y    float32 `json:"y"`
	W    float32 `json:"w"`
	H    float32 `json:"h"`

	Text   string  `json:"text,omitempty"`
	Size   float32 `json:"size,omitempty"`
	Weight int     `json:"weight,omitempty"` // as in CSS: 400, 500, 600
	Symbol string  `json:"symbol,omitempty"`
	State  string  `json:"state,omitempty"` // on, off, disabled, prominent, danger...
	Ink    string  `json:"ink,omitempty"`   // the system color of a mark: red, orange, green, blue, gray
}

// Scene is one window of components.
type Scene struct {
	Name  string `json:"name"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	Cells []Cell `json:"cells"`
	// Quiet scenes are measured without the keyboard: the programs only
	// pretend to be in front.
	Quiet bool `json:"-"`
}

// Sample is the sentence the text scene sets, the product's own mix of
// Chinese, Latin letters and digits.
const Sample = "等你看 release 1.4 好吗？"

// All returns every scene.
func All() []Scene {
	return []Scene{text(), icons(), controls(), inputs(), avatars(), moving(), marks(), Bars, Stretch, Window}
}

// Named returns the scene called name.
func Named(name string) (Scene, error) {
	for _, s := range All() {
		if s.Name == name {
			return s, nil
		}
	}
	return Scene{}, fmt.Errorf("no scene %q", name)
}

// Window is the whole window: mywhale itself, with made up data, beside one
// the system lays out. It has no cells: the two hold different things, and
// what is compared are the parts every window has.
var Window = Scene{Name: "window", W: 1240, H: 820, Cells: []Cell{}}

// Bars is a list to scroll: how its scroll bar looks, comes, goes and is
// used, under each of the system's settings for them.
var Bars = Scene{Name: "bars", W: 420, H: 420, Cells: []Cell{
	{ID: "list", Kind: "scroll", X: 60, Y: 60, W: 300, H: 300},
}}

// Stretch is a window that changes size, with a red square that keeps 24
// points from its right and bottom edges: a frame drawn late shows it nearer
// or farther.
var Stretch = Scene{Name: "stretch", W: 620, H: 460, Cells: []Cell{
	{ID: "corner", Kind: "corner", X: 620 - 24 - 40, Y: 460 - 24 - 40, W: 40, H: 40},
	{ID: "caret", Kind: "area", State: "filled", Text: Sample, X: 24, Y: 60, W: 280, H: 110},
}}

func text() Scene {
	s := Scene{Name: "text", W: 760, H: 480}
	y := float32(48)
	for _, size := range []float32{11, 13, 15, 22} {
		for i, w := range []int{400, 500, 600} {
			h := float32(int(size*1.6) + 4)
			s.Cells = append(s.Cells, Cell{
				ID: fmt.Sprintf("text-%g-%d", size, w), Kind: "text",
				X: 20 + float32(i)*245, Y: y, W: 235, H: h, Text: Sample, Size: size, Weight: w,
			})
		}
		y += float32(int(size*1.6)) + 24
	}
	return s
}

// symbols are the ones mywhale shows in its toolbar, cards and rows.
var symbols = []string{
	"plus", "sidebar.left", "magnifyingglass", "folder", "questionmark.bubble", "chevron.right",
	"doc.text", "shippingbox", "repeat", "arrow.up", "xmark", "checkmark.seal.fill",
}

// icons sets each symbol in a box of 32 points, as a button centers it, in
// the grades of mywhale's theme: size and weight.
func icons() Scene {
	s := Scene{Name: "icons", W: 480, H: 250}
	for row, g := range []struct {
		size   float32
		weight int
	}{{17, 400}, {15, 500}, {12, 500}, {9, 600}} {
		for col, name := range symbols {
			s.Cells = append(s.Cells, Cell{
				ID: fmt.Sprintf("icon-%s-%g", name, g.size), Kind: "symbol", Symbol: name,
				X: 24 + float32(col)*36, Y: 48 + float32(row)*44, W: 32, H: 32, Size: g.size, Weight: g.weight,
			})
		}
	}
	return s
}

// controls are the buttons, switches and pickers, each state in a cell.
func controls() Scene {
	s := Scene{Name: "controls", W: 720, H: 420}
	col, y := 0, float32(48)
	add := func(kind, state, text string) {
		s.Cells = append(s.Cells, Cell{
			ID: kind + "-" + state, Kind: kind, State: state, Text: text,
			X: 24 + float32(col)*170, Y: y, W: 150, H: 40,
		})
		if col++; col == 4 {
			col, y = 0, y+52
		}
	}
	next := func() {
		if col > 0 {
			col, y = 0, y+52
		}
	}
	add("button", "plain", "批准")
	add("button", "prominent", "拒绝")
	add("button", "danger", "删掉")
	add("button", "disabled", "批准")
	add("toggle", "on", "")
	add("toggle", "off", "")
	add("toggle", "disabled", "")
	add("tool", "rest", "sidebar.left")
	add("checkbox", "on", "开机时打开")
	add("checkbox", "off", "开机时打开")
	add("checkbox", "disabled", "开机时打开")
	add("button", "prominent-disabled", "批准")
	add("button", "large", "存储")
	add("button", "large-prominent", "存储")
	add("button", "small", "没错")
	next()
	add("segmented", "first", "今天|本周|全部")
	add("popup", "rest", "跟随系统|浅色|深色")
	add("slider", "half", "")
	add("progress", "half", "")
	return s
}

// inputs are the text fields: a single line and several.
func inputs() Scene {
	s := Scene{Name: "inputs", W: 640, H: 420}
	add := func(kind, state, text string, x, y, w, h float32) {
		s.Cells = append(s.Cells, Cell{ID: kind + "-" + state, Kind: kind, State: state, Text: text, X: x, Y: y, W: w, H: h})
	}
	add("field", "empty", "搜索鲸鱼", 24, 56, 280, 34)
	add("field", "filled", "发布说明 release 1.4", 336, 56, 280, 34)
	add("area", "empty", "跟小鲸说", 24, 116, 280, 110)
	add("area", "filled", "是，要改两个文件，再跑一次发布检查。改动在下面，你看过我再动。\nrelease 1.4 好吗？", 336, 116, 280, 110)
	return s
}

// avatars puts the whales beside the system's own icons, at the sizes
// mywhale shows them.
func avatars() Scene {
	s := Scene{Name: "avatars", W: 720, H: 300}
	names := []string{"小鲸", "1.4 发版", "东京之行", "练口语", "夜里的构建"}
	apps := []string{"Messages", "Notes", "Mail", "Contacts", "Reminders"}
	x := float32(24)
	for _, size := range []float32{88, 36, 28} {
		for i, n := range names {
			y := 56 + float32(i/3)*(size+12)
			at := x + float32(i%3)*(size+12)
			s.Cells = append(s.Cells, Cell{
				ID: fmt.Sprintf("avatar-%d-%g", i, size), Kind: "avatar", Text: n, Symbol: apps[i], X: at, Y: y, W: size, H: size, Size: size,
			})
		}
		x += 3*(size+12) + 16
	}
	return s
}

// moving holds what moves: a switch, and buttons that open things.
func moving() Scene {
	s := Scene{Name: "moving", W: 640, H: 460}
	s.Cells = []Cell{
		{ID: "flip", Kind: "toggle", State: "off", X: 24, Y: 56, W: 80, H: 40},
		{ID: "popover", Kind: "popover", Text: "显示详情", X: 260, Y: 56, W: 120, H: 40},
		{ID: "sheet", Kind: "sheet", Text: "删掉小鲸？", X: 460, Y: 56, W: 120, H: 40},
		{ID: "caret", Kind: "field", State: "filled", Text: "跟小鲸说", X: 24, Y: 400, W: 220, H: 34},
		{ID: "scroll", Kind: "scroll", X: 24, Y: 120, W: 200, H: 260},
	}
	return s
}

// marks are the signs of state and the icons: dots, the count in a sidebar,
// symbols in each way of coloring them, the tiles of System Settings'
// sidebar, and the spinner.
func marks() Scene {
	s := Scene{Name: "marks", W: 640, H: 420, Quiet: true}
	add := func(c Cell) { s.Cells = append(s.Cells, c) }
	for i, ink := range []string{"orange", "blue", "red", "green"} {
		add(Cell{ID: "dot-" + ink, Kind: "dot", Ink: ink, X: 24 + float32(i)*40, Y: 48, W: 24, H: 24})
	}
	for i, size := range []float32{SpinMini, SpinSmall} {
		add(Cell{ID: fmt.Sprintf("spin-%g", size), Kind: "spin", Size: size, X: 200 + float32(i)*40, Y: 48, W: 24, H: 24})
	}
	// Each sign as it stands beside text of 11 and of 13 points.
	for row, size := range []float32{11, 13} {
		for col, m := range []struct{ name, state, ink string }{
			{"exclamationmark.circle.fill", "palette", "red"}, {"checkmark.seal.fill", "palette", "green"}, {"questionmark.bubble.fill", "palette", "orange"},
			{"pencil.circle.fill", "palette", "orange"}, {"exclamationmark.triangle.fill", "multicolor", "gray"}, {"exclamationmark.circle.fill", "multicolor", "gray"},
			{"bell.badge", "hierarchical", "blue"}, {"stop.circle.fill", "mono", "label"},
		} {
			kind := "sign"
			if m.state == "hierarchical" {
				kind = "layers" // the system blends its fainter layers in a wider space of color
			}
			add(Cell{ID: fmt.Sprintf("sign-%s-%s-%g", m.name, m.state, size), Kind: kind, Symbol: m.name, State: m.state, Ink: m.ink, Size: size,
				X: 24 + float32(col)*40, Y: 88 + float32(row)*36, W: 32, H: 28})
		}
	}
	for i, t := range Tiles {
		add(Cell{ID: "tile-" + t.Pane, Kind: "tile", Text: t.System, Symbol: t.Symbol, Ink: t.Ink, X: 24 + float32(i)*40, Y: 168, W: 28, H: 28, Size: 20})
	}
	// A sidebar's rows, as wide as its list, 32 apart: the reference has one
	// list, which stands where the rows are.
	for i, r := range []struct{ id, state, text string }{{"plain", "", ""}, {"count", "count", "6"}, {"chosen", "chosen", "6"}} {
		add(Cell{ID: "side-" + r.id, Kind: "side", Symbol: "tray", State: r.state, Text: r.text, X: 24, Y: 220 + float32(i)*32, W: 240, H: 32})
	}
	for i, r := range []struct {
		id, symbol string
		weight     int
	}{{"row", "folder", 400}, {"head", "folder", 600}, {"push", "plus", 400}, {"chevron", "chevron.right", 600}} {
		add(Cell{ID: "icon-" + r.id, Kind: "grade", State: r.id, Symbol: r.symbol, Weight: r.weight, X: 300 + float32(i)*44, Y: 220, W: 36, H: 32})
	}
	add(Cell{ID: "icon-hero", Kind: "grade", State: "hero", Symbol: "tray", Weight: 400, X: 300, Y: 270, W: 80, H: 60})
	return s
}

// The sizes of the system's spinner.
const (
	SpinMini  float32 = 10
	SpinSmall float32 = 16
)

// Tiles are tiles of System Settings, by the type of file whose icon each
// is, with the symbol and the color mywhale would draw it with.
var Tiles = []struct{ Pane, System, Symbol, Ink string }{
	{"general", "com.apple.graphic-icon.gear", "gear", "gray"},
	{"notifications", "com.apple.graphic-icon.notifications", "bell.badge.fill", "red"},
	{"files", "com.apple.graphic-icon.file-sharing", "folder.fill", "cyan"},
	{"focus", "com.apple.graphic-icon.focus", "moon.fill", "indigo"},
	{"privacy", "com.apple.graphic-icon.privacy", "hand.raised.fill", "blue"},
	{"energy", "com.apple.graphic-icon.energy", "bolt.fill", "green"},
}
