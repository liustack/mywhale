// Package skills 是技能：装在这台电脑上的本事，别的 agent 也用得上。这里有界面需要的数据和动作，只能看。
package skills

import (
	"slices"
	"strings"
	"time"
)

// Installed 是装在这台电脑上的一个技能，放在各家 agent 共用的文件夹里。应用只读，不改也不删。
type Installed struct {
	ID         int64 // 见 InstalledID
	Name, When string
	Body       string // Markdown
	ByName     bool   // 你点它的名字才用，鲸鱼自己不拿
	Files      []Carried
	Left       []string // 指到它外面的链接，鲸鱼那份里没有
	Path       string   // 它的文件夹在哪
	Place      string   // 同上，写给人看的，家目录是 ~
	Changed    time.Time

	Why     string // 没到鲸鱼手上的原因，一句话，空的就是好好的
	Detail  string // 原话，多半是英文，没有就空着
	Fixable bool   // 再试一次有用，不用去改它的文件
	// Missed 是没拿到的那几头鲸鱼，原因和哪一头没关系时是空的。Waiting 是还不知道拿没拿到的，要等你跟它说下一句话。
	Missed, Waiting []int64
}

// Carried 是随技能带的一个文件是什么样，里面写着什么不知道。
type Carried struct {
	Path   string // 从技能的文件夹算起，用斜杠
	Size   int64
	Script bool
}

// Root 是装技能的那个文件夹。
type Root struct {
	Path, Place string // 见 Installed
	Unread      string // 这会儿读不出来，这是原话。Installed 给的就还是上次读到的
	Absent      bool   // 还没有这个文件夹，在访达里显示不了
}

// Library 是这台电脑上装着的技能，只能看。
type Library interface {
	Installed() []Installed // 照文件夹的名字排
	Root() Root
	// Again 把没到鲸鱼手上的再送一次。
	Again() error
	// Watch 在装着的技能或哪头鲸鱼拿没拿到有变化时叫一声 fn，可能来自任何协程。
	Watch(fn func()) (stop func())
}

// Search 找提到 query 的技能：名字、什么时候用和正文里有它的。
func Search(lib Library, query string) []Installed {
	low := strings.ToLower(strings.TrimSpace(query))
	return slices.DeleteFunc(lib.Installed(), func(k Installed) bool {
		return !strings.Contains(strings.ToLower(k.Name+"\n"+k.When+"\n"+k.Body), low)
	})
}
