// Package skills 是技能：把一套做法存下来，以后照着再做一遍。这里有界面需要的数据和动作。
package skills

import "time"

// Skill 是技能库里的一个，全文另外要。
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

// Library 是技能库。
type Library interface {
	Skills() []Skill // 照短名排
	Search(query string) []Skill
	Text(id int64) (Text, error)
	// Watch 在技能、草稿或哪头鲸鱼拿没拿到有变化时叫一声 fn，可能来自任何协程。
	Watch(fn func()) (stop func())

	// Teach 把你教的一件事照原话说给主鲸鱼，它写成草稿等你收下，不清楚的会在对话里问你。
	// 给回这句话在哪。
	Teach(text string) (Place, error)
	// Restore 把删掉的一个照原样放回来，来处和给不给所有鲸鱼也照原样。
	Restore(k Skill, t Text) (int64, error)
	// Update 换掉全文，用着它的鲸鱼下一轮起照新的做。
	Update(id int64, t Text) error
	Delete(id int64) error
	SetForEveryone(id int64, on bool) error
	// SetForWhale 只管一头鲸鱼，比 SetForEveryone 说了算。和 SetForEveryone 一样的时候等于 Follow：
	// 拨回和大家一样，它就又跟着大家。
	SetForWhale(id, whale int64, on bool) error
	// Follow 收回一头鲸鱼单独的开关，它从此跟着 SetForEveryone 走。没单独设过的不变。
	Follow(id, whale int64) error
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
