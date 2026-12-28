// Package skills 是技能：装在这台电脑上的本事，和以前在应用里存下的做法。这里有界面需要的数据和动作。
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
}

// Skill 是以前在应用里存下的一个，全文另外要。
type Skill struct {
	ID       int64
	Name     string // 鲸鱼叫它的短名，小写英文
	Title    string // 给你看的名字
	When     string // 什么时候用它，鲸鱼只凭这一句决定要不要翻开
	Everyone bool   // 所有鲸鱼都有，除了单独关掉的
	Files    int    // 随带几个文件
	From     Place  // 从哪段对话里存下的
	Changed  time.Time
}

// Place 是一头鲸鱼的对话里的一段，从哪条到哪条。零值是没有，或者说不清。
type Place struct{ Whale, From, To int64 }

// File 是随技能带的一个文件：脚本、参考、模板。
type File struct {
	Path    string // 从技能的文件夹算起，用斜杠
	Content []byte
}

// Text 是一个技能的全文。
type Text struct {
	Name  string // 空着就由应用起一个
	Title string
	When  string
	Body  string // Markdown，怎么做
	Files []File
}

// State 是一个技能在一头鲸鱼那里的样子。好好的不写字，所以只有 InForce 能什么都不写。
type State string

const (
	Off     State = "off"
	Waiting State = "waiting"  // 开了，还没听 dsh 说它拿到了。它还没开口的话，要等你跟它说下一句话
	InForce State = "in_force" // dsh 说它拿到了
	Failed  State = "failed"   // 开了，但是没拿到，Why 说为什么
)

// Use 是一个技能在一头鲸鱼那里怎么样。
type Use struct {
	Skill, Whale int64
	Own          bool // 单独开过关过，不跟着所有鲸鱼
	State        State
	Why          string // 没拿到的原因，一句话
	Detail       string // 系统给的原话，多半是英文，没有就空着
}

// Shelf 是一头鲸鱼的技能。
type Shelf struct {
	Uses []Use // 技能库里的每一个，关着的也在
	// Strangers 是别人放在它技能文件夹里的，应用不认识也不动，但是鲸鱼读得到。
	Strangers []string
	Dir       string
}

// Phase 是一份草稿写到哪了。
type Phase string

const (
	Writing  Phase = "writing"  // 鲸鱼在写
	Ready    Phase = "ready"    // 等你点头，对话里也有一张卡片
	Unformed Phase = "unformed" // 没写成，Why 说为什么
)

// Draft 是一份还没成的技能。你点头之前哪头鲸鱼都没有它。
type Draft struct {
	ID         int64
	Whale      int64 // 谁写的
	From, To   int64 // 照对话里从哪条到哪条写的
	Hint       string
	Improves   int64 // 是给哪个技能改的，0 是新的
	Phase      Phase
	Why        string
	Text       Text // 写好了才有
	At, Edited time.Time
}

// Library 是这台电脑上的技能，和以前存下的。
type Library interface {
	Installed() []Installed // 照文件夹的名字排
	Root() Root
	// Again 把没到鲸鱼手上的再送一次，装着的和存下的都算。
	Again() error

	Skills() []Skill // 照短名排
	Search(query string) []Skill
	Text(id int64) (Text, error)
	// Watch 在技能、草稿或哪头鲸鱼拿没拿到有变化时叫一声 fn，可能来自任何协程。
	Watch(fn func()) (stop func())

	// Update 换掉全文，用着它的鲸鱼下一轮起照新的做。
	Update(id int64, t Text) error
	// OfWhale 是一头鲸鱼的技能，Uses 是一个技能在每头鲸鱼那里怎么样。
	OfWhale(whale int64) Shelf
	Uses(id int64) []Use

	// Drafts 是全部草稿，新的在前。
	Drafts() []Draft
	// Ask 让鲸鱼把对话里从 from 到 to 的做法写成技能。写好了才有卡片，写的过程看 Drafts。
	// improves 是改进已有的哪个技能，0 是新写一个。
	Ask(whale, from, to int64, hint string, improves int64) error
	// Drop 不要一份草稿。
	Drop(draft int64) error
}

// Search 找提到 query 的技能，装着的和以前存下的。
func Search(lib Library, query string) (installed []Installed, kept []Skill) {
	query = strings.TrimSpace(query)
	low := strings.ToLower(query)
	return slices.DeleteFunc(lib.Installed(), func(k Installed) bool {
		return !strings.Contains(strings.ToLower(k.Name+"\n"+k.When+"\n"+k.Body), low)
	}), lib.Search(query)
}
