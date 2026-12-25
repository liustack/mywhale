// Package whales 是鲸鱼列表：界面需要的数据和动作，以及列表本身。
package whales

import (
	"time"

	"github.com/liustack/mywhale/locales"
)

// State 是一头鲸鱼此刻的样子，头像照着它画。取值和 avatar 包一致。
type State string

const (
	Idle     State = "idle"
	Thinking State = "thinking"
	Working  State = "working"
	Waiting  State = "waiting" // 在等你
	Blocked  State = "blocked" // 被卡住
	Done     State = "done"
)

// Whale 是列表里的一头鲸鱼。
type Whale struct {
	ID      int64
	Name    string
	Look    Look   // 长相，新建时定的，改名不变
	Duty    string // 它管的事，一句话
	Main    bool   // 主鲸鱼
	State   State
	Doing   string // 此刻在做什么，空着就按状态说
	Wait    string // 你的话还没送到它那里，是在等什么。没在等就空着
	Last    string // 最新一句
	LastAt  time.Time
	Unread  int
	Waiting int // 等你处理的有几件
	Pinned  bool
}

// Job 是它负责什么。主鲸鱼没写就是什么事都行，别的没写就是空的。
func (k Whale) Job() string {
	if k.Main && k.Duty == "" {
		return locales.OneThingAnything()
	}
	return k.Duty
}

// Pod 是鲸群。Whales 按该显示的顺序给，置顶的在前。
type Pod interface {
	Whales() []Whale
	// Watch 在鲸群有变化时叫一声 fn，可能来自任何协程。
	Watch(fn func()) (stop func())
	Rename(id int64, name string) error
	// SetDuty 改它管的事，空着就是还没接事。存好就返回，等鲸鱼都闲下来才换上，正在做的那一轮照旧的做。
	SetDuty(id int64, duty string) error
	SetPinned(id int64, on bool) error
	// Reorder 换列表里的顺序，ids 是列表里全部的鲸鱼。
	Reorder(ids []int64) error
	// Seen 说用户看过这头鲸鱼的对话了，未读清零，做完了的不再打勾。
	Seen(id int64)
	// Facing 说用户正看着哪头鲸鱼的对话，窗口要在最前面。0 是没在看。它的事就不弹通知。
	Facing(id int64)
	Delete(id int64) error
}
