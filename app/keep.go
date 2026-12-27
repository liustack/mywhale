package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/theme"
)

// Saved 是关掉窗口时的样子，再打开还是它。
type Saved struct {
	Whale       int64
	HideSidebar bool `json:",omitempty"`
	// AwaitSecond 是还只有一个目标、左栏在等第二个：有了它就自己打开一次。
	AwaitSecond   bool                `json:",omitempty"`
	HideInspector bool                `json:",omitempty"`
	Sidebar       float32             `json:",omitempty"` // 两边的栏拖成多宽，没拖过是 0
	Inspector     float32             `json:",omitempty"`
	Places        map[int64]chat.Spot `json:",omitempty"` // 每条对话滚到哪
	// Fresh 是空白页上写了还没发的。
	Fresh string `json:",omitempty"`
	// Talked 是你最近跟谁说过话，小面板默认发给它。
	Talked int64 `json:",omitempty"`
	// Quick 是小面板里写了还没发的，QuickTo 是要发给谁。
	Quick   string `json:",omitempty"`
	QuickTo int64  `json:",omitempty"`
	// Summon 是随时叫出小面板的快捷键，空着就是没设。
	Summon string `json:",omitempty"`
	// TextSize 是选过的正文字号，没选过是 0。
	TextSize float32 `json:",omitempty"`
	// Pane 是设置停在哪一页，没打开过是空的。
	Pane Pane `json:",omitempty"`
	// NoSearch 是你已经知道这个账号没有联网搜索，不用再说。
	NoSearch bool `json:",omitempty"`
}

// Load 读上次存下的样子。第一次打开没有这个文件，给一份全新的。
func Load(path string) (Saved, error) {
	fresh := Saved{HideSidebar: true, AwaitSecond: true, Summon: ui.KeyShortcut{Mods: ui.Alt, Key: ui.KeySpace}.Accelerator()}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fresh, nil
	}
	if err != nil {
		return fresh, err
	}
	var v Saved
	if err := json.Unmarshal(data, &v); err != nil {
		return fresh, err
	}
	return v, nil
}

// Save 存下来。先写旁边再换过去，写一半断电也不会弄坏旧的。
func (v Saved) Save(path string) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// Now 是窗口此刻的样子。只在界面的协程里调用。
func (w *Window) Now() Saved {
	v := Saved{Whale: w.whale.Peek(), Fresh: w.written(), HideSidebar: !w.left.Peek(), HideInspector: !w.right.Peek(), AwaitSecond: w.saved.AwaitSecond, Summon: w.saved.Summon, Talked: w.talked, Quick: w.quick.draft.Text.Peek(), TextSize: w.Text.Peek(), Pane: w.Pane.Peek(), NoSearch: w.unsearched.Peek(),
		Sidebar: w.drags[0].Peek(), Inspector: w.drags[1].Peek(), Places: map[int64]chat.Spot{}}
	if v.Quick != "" {
		v.QuickTo = w.quick.to.Peek()
	}
	// 没打开过的对话，位置照旧留着。
	for id, p := range w.saved.Places {
		if w.threads[id] == nil {
			v.Places[id] = p
		}
	}
	for id, t := range w.threads {
		if p := t.Place(); p.Entry != 0 {
			v.Places[id] = p
		}
	}
	return v
}

// resize 把字调大或调小几档，到头就停。
func (w *Window) resize(steps int) {
	at := slices.Index(theme.TextSizes, w.Text.Peek()) + steps
	w.Text.Set(theme.TextSizes[min(max(at, 0), len(theme.TextSizes)-1)])
}

// Summon 是随时叫出小面板的快捷键，SetSummon 换一个。
func (w *Window) Summon() ui.KeyShortcut {
	k, err := ui.ParseKeyShortcut(w.saved.Summon)
	if err != nil {
		return ui.KeyShortcut{} // 存的文件被改坏了，当没设
	}
	return k
}

// SetSummon 换一个叫出小面板的快捷键，零值是不要。
func (w *Window) SetSummon(k ui.KeyShortcut) {
	w.saved.Summon = ""
	if !k.IsZero() {
		w.saved.Summon = k.Accelerator()
	}
}
