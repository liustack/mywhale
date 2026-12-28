// Package computer 是让鲸鱼操作这台电脑：开关，打开之前该让你知道的事，和要你在系统设置里允许的两样。
package computer

import "slices"

// Name 是对话里那张卡片说的是操作电脑，不是日历。
const Name = "computer"

// Permission 是 macOS 要你给的一种权限，界面上说的是要它做什么。
type Permission string

const (
	Control Permission = "control" // 动手：点击和打字
	Screen  Permission = "screen"  // 看屏幕
)

// Grant 是一种权限给到了哪一步。
type Grant string

const (
	Looking Grant = ""        // 还没问完系统
	Unknown Grant = "unknown" // 问了，没答上来
	None    Grant = "none"
	Some    Grant = "some" // 只给了几个应用
	All     Grant = "all"
)

// Use 是鲸鱼能不能操作这台电脑。默认关着，开一次所有鲸鱼都能用。
type Use struct {
	On bool
	// Everyone 是给所有鲸鱼，以后新来的也有，除了 Except 里的。不是就只给 Only 里点了名的。
	Everyone     bool
	Except, Only []int64
	// Pending 是开关还没生效，要等所有鲸鱼都闲下来换上。
	Pending bool
	// Supported 是系统够新，不够新就开不了。Needs 是最低的 macOS 版本，System 是这台电脑的。
	Supported     bool
	Needs, System string
	// Usable 是真正动手的那个程序在，也对得上。
	Usable          bool
	Control, Screen Grant
	// Apps 是你说过「以后不问」的应用，哪头鲸鱼都直接用得了。
	Apps []App
}

// App 是你说过「以后不问」的一个应用。
type App struct {
	ID   int64
	Name string
}

// Has 报告这一头能不能用。
func (u Use) Has(whale int64) bool {
	if u.Everyone {
		return u.On && !slices.Contains(u.Except, whale)
	}
	return u.On && slices.Contains(u.Only, whale)
}

// Open 报告这台电脑上有没有得开。
func (u Use) Open() bool { return u.Supported && u.Usable }

// Lacks 报告系统设置里还差不差。没问过、问不出来的不算差。
func (u Use) Lacks() bool { return u.Control == None || u.Screen == None }

func (u Use) grant(p Permission) Grant {
	if p == Screen {
		return u.Screen
	}
	return u.Control
}

// Switch 是操作电脑的开关。
type Switch interface {
	Computer() Use
	Watch(fn func()) (stop func())
	// Look 同 Watch，听着的时候还隔一会儿问一次系统，你在系统设置里一允许就知道。
	Look(fn func()) (stop func())
	// Set 管开和关，不动给了谁。
	Set(on bool) error
	// SetEveryone 给所有鲸鱼，或者改成只给点了名的，不动开和关。
	SetEveryone(everyone bool) error
	// LetWhale 单独给一头，或者不给它。
	LetWhale(whale int64, may bool) error
	// Allow 打开系统设置里给这种权限的那一页，旁边一张卡片写着 how。
	Allow(p Permission, how string) error
	// TakeBack 收回一个「以后不问」，下一次要动它又来问你。
	TakeBack(app int64) error
}
