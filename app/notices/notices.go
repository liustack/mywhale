// Package notices 是系统通知：哪几类要弹，系统让不让弹。
package notices

import "github.com/liustack/mywhale/locales"

// Kind 是一类通知，一类一个开关。取值和 engine 包一致。
type Kind string

const (
	NeedsYou    Kind = "needs_you" // 没做成的、花到上限停了的也归它
	TaskDone    Kind = "task_done"
	RoutineDone Kind = "routine_done"
)

// Kinds 是全部几类，照该显示的顺序。
var Kinds = []Kind{NeedsYou, TaskDone, RoutineDone}

// Words 是一类通知的说法。
var Words = map[Kind]func() string{
	NeedsYou: locales.NoticesNeedsYou, TaskDone: locales.NoticesTaskDone, RoutineDone: locales.NoticesRoutineDone,
}

// Bell 是通知的开关。
type Bell interface {
	Muted(k Kind) bool
	Mute(k Kind, on bool) error
	// Blocked 报告系统是不是不让弹。要等第一次真的去弹才知道，系统也没有地方能提前问。
	Blocked() bool
	// OpenSystem 打开系统设置里通知那一页。
	OpenSystem() error
	Watch(fn func()) (stop func())
}
