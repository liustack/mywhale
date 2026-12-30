// Package whales 是鲸鱼列表：界面需要的数据和动作，以及列表本身。
package whales

import (
	"slices"
	"time"

	"github.com/liustack/mywhale/app/models"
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
	ID   int64
	Name string
	Look Look   // 长相，新建时定的，改名不变
	Duty string // 它的目标，一段话
	// Kind 和 DoneWhen 是目标怎么算数，没人说过就空着。
	Kind     Kind
	DoneWhen string
	// Reached 是你点头说做成了的时候，还没有就是零值。
	Reached time.Time
	Main    bool // 主鲸鱼
	State   State
	Doing   string // 此刻在做什么，空着就按状态说
	Wait    string // 你的话还没送到它那里，是在等什么。没在等就空着
	Door    string // 有结果等它自己接着做，还没开始，是在等什么。只写看不出来的那几种，没有就空着
	Hands   string // 正在用电脑或浏览器时的那一句，它的支线在用也算。没在用就空着
	Last    string // 最新一句
	LastAt  time.Time
	Unread  int
	Waiting int // 要你处理的有几件，推迟了的不算
	PutOff  int // 你说了以后再说的有几件。它为这几件停着，但这会儿不用你
	Pinned  bool
	// Archived 是收起来了：对话、记忆、文件都在，例行任务停着，对它说一句话就回来。
	// Stopped 是那时停下的例行任务里，还有几个没问过你要不要接着。
	Archived bool
	Stopped  int
	// Dir 是它的文件夹，话里相对的路径从那里算起。
	Dir        string
	Permission Permission    // 能改哪里的文件
	Model      models.Choice // 它另用的模型，零值是跟着设置
}

// Missed 是你不在一头鲸鱼的对话里时出了哪些事，应用自己数的。After 是你离开时的最后一条，那些都在它底下。
type Missed struct {
	After   int64
	Threads Came    // 有了结果的支线，核对过的和它说做完了的都算
	Runs    Came    // 跑完的自动化，到点的提醒也算
	Failed  Came    // 这两样里没做成的
	Waiting []int64 // 来要你定、那时还没定的，和「需要你的」里的是同一个号
	Halted  []int64 // 那时停在半路、这会儿还等你定的支线
}

// Came 是一种事出了几件，First 是头一件在哪一条。
type Came struct {
	Count int
	First int64
}

// Here 是左栏里的那些，Away 是归档了的。
func Here(all []Whale) []Whale { return pick(all, false) }
func Away(all []Whale) []Whale { return pick(all, true) }

func pick(all []Whale, archived bool) []Whale {
	return slices.DeleteFunc(slices.Clone(all), func(k Whale) bool { return k.Archived != archived })
}

// HeldBack 是 Archive 说它手上还有事，没收起来。Why 是什么事，一句给人看的话。Stoppable 是能先停掉再收，
// 见 Pod.StopAndArchive。在等别的鲸鱼，或者别的鲸鱼在等它，停了就断了，不能。
type HeldBack struct {
	Why       string
	Stoppable bool
}

func (h *HeldBack) Error() string { return h.Why }

// Pod 是鲸群。Whales 按该显示的顺序给，置顶的在前，归档了的在最后。
type Pod interface {
	Whales() []Whale
	// Watch 在鲸群有变化时叫一声 fn，可能来自任何协程。
	Watch(fn func()) (stop func())
	Rename(id int64, name string) error
	// SetDuty 改它的目标，可以清空。存好就返回，等鲸鱼都闲下来才换上，正在做的那一轮照旧的做。
	SetDuty(id int64, duty string) error
	// SetCounts 改目标怎么算数：哪一种，怎么算成。改了就算你定的，鲸鱼不再自己改。
	SetCounts(id int64, kind Kind, doneWhen string) error
	SetPinned(id int64, on bool) error
	// SetPermission 换它能改哪里的文件。手上那一轮照旧的做完，已经在等你的卡片还等你定。
	SetPermission(id int64, p Permission) error
	// SetModel 给它另选一个模型，零值是跟回设置里的。手上那一轮照旧的做完。
	SetModel(id int64, c models.Choice) error
	// Reorder 换列表里的顺序，ids 是列表里全部的鲸鱼。
	Reorder(ids []int64) error
	// Seen 说用户在这头鲸鱼的对话里，或者刚刚还在，到这一刻为止的都看过了：未读清零，做完了的不再打勾。
	// missed 不是 nil 就把他不在时出了哪些事交给它，没有就不叫，可能来自任何协程，引擎没起来就等它起来。
	Seen(id int64, missed func(Missed))
	// Facing 说用户正看着哪头鲸鱼的对话，窗口要在最前面。0 是没在看。它的事就不弹通知。
	Facing(id int64)
	// Archive 收起一头，手上还有事的不收。done 是它的目标做成了，记下做成了，不然是放下。
	// Unarchive 放它回来。Unreach 撤销归档时记下的做成了，你在卡片上点过的不动。
	Archive(id int64, done bool) error
	// StopAndArchive 是手上有事时的 Archive：先停下它那一轮、它的支线和自动化，没定的卡片作废，停好了再收。
	// 停不下来的，或者在等别的鲸鱼、别的鲸鱼在等它的，照样是 HeldBack，什么都不收。
	StopAndArchive(id int64, done bool) error
	Unreach(id int64) error
	Unarchive(id int64) error
	// Settle 说归档时停下的例行任务接不接着。接着的话，还归档着的也一起回来，所以它也是撤销。
	Settle(id int64, goOn bool) error
	Delete(id int64) error
}
