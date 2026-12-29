// Package routines 是例行任务：到点或某件事发生时鲸鱼自己去做的事。
package routines

import (
	"time"

	"github.com/liustack/mywhale/locales"
)

// Trigger 说什么时候做。Cron、At、Folder 只填一样。
type Trigger struct {
	Cron    string    // 五段的 cron，照 Spec.Timezone 的钟点
	At      time.Time // 只做一次
	Folder  string    // 这个文件夹里有文件变了，只在应用开着时有效，不看子文件夹
	Pattern string    // 只看名字像这样的文件，比如 *.pdf，空着是全部
	Once    bool      // 等到头一批文件就算办完，只和 Folder 一起
	Until   time.Time // 最晚等到什么时候，零值是一直等。有它就有 Once
}

// Spec 是一件例行任务里你能定的那些。Prompt 和 Remind 只填一样，填 Remind 的是提醒。
type Spec struct {
	Title    string
	Prompt   string // 到时候跟鲸鱼说的话
	Remind   string // 到时候跟你说的话。谁都不用干活，不花钱，错过了总会补
	Trigger  Trigger
	Timezone string        // 空着就用这台电脑的
	Limit    int64         // 一次最多用多少 token，0 是照设置里的
	Stale    time.Duration // 错过多久以上就不补了，0 是总要补一次
	// FollowUp 是鲸鱼给自己定的回头看：到点它在对话里再看一眼 Prompt，不开支线。只做一次，改不成别的样子。
	FollowUp bool
}

// Routine 是一件例行任务。
type Routine struct {
	ID     int64
	Whale  int64
	Title  string
	When   string    // 每个工作日 09:00，提醒 · 每周五 17:00
	Next   time.Time // 没有下一次就是零值：停着，盯着文件夹，或者只做一次的已经做过
	Last   string    // 上一次的结果，一句话
	LastOK bool
	Ran    time.Time // 上一次是什么时候，没做过是零值
	Over   bool      // 上一次是花到上限停下的
	Paused bool
	Spec   Spec
	Entry  int64 // 你在哪一句话里要的，0 是自己建的
}

// Called 是一件例行任务什么时候做的说法，是提醒的先说它是提醒。
func Called(s Spec, when string) string {
	switch {
	case s.FollowUp:
		return locales.WhenFollowUp(when)
	case s.Remind == "":
		return when
	}
	return locales.WhenReminder(when)
}

// Status 是一次做得怎么样。取值和 routine 包一致。
type Status string

const (
	Waiting     Status = "waiting"
	Running     Status = "running"
	Done        Status = "done"
	Failed      Status = "failed"
	Interrupted Status = "interrupted"
	OverLimit   Status = "over_cap"        // 花到上限停下的
	Expired     Status = "skipped_expired" // 错过太久，没有补
	Overlapped  Status = "skipped_overlap" // 上一次还没做完，这次跳过
)

// Cause 是这一次为什么做。取值和 routine 包一致。
type Cause string

const (
	Scheduled Cause = "scheduled" // 到点了
	CatchUp   Cause = "catch_up"  // 错过了，补的
	Manual    Cause = "manual"    // 你点的
	Changed   Cause = "event"     // 盯的文件夹变了
	Resumed   Cause = "resumed"   // 连着没做成停用了，你启用以后补的
)

// Run 是做过的一次。
type Run struct {
	ID             int64
	Due            time.Time // 本来该什么时候做
	Started, Ended time.Time
	Status         Status
	Cause          Cause
	Missed         int    // 之前还错过几次，只补这一次
	Task           int64  // 做它的那个后台任务，没做成就是 0
	Spent          int64  // token
	Line           string // 怎么样，一句话。错过、补跑、没补都说清
	Said           string // 回头看那一次它没出声，后来又写下的话，没有就空着
}

// Trial 是试过的一次：鲸鱼照着从头走一遍，只看不动。它不算做过的一次。
type Trial struct {
	ID     int64
	At     time.Time
	Status Status // 没有等着做、错过这几样
	Spent  int64  // token
	Said   string // 它走完以后说的
	Why    string // 没走完是为什么
	// Slipped 说有一步没挡住，真的做了，Why 是哪一步。别的时候什么都没改。
	Slipped bool
	// Would 是它本来会做的，Asks 是里面本来要先问你的，单独列。Looked 是它看过的。
	Would, Asks, Looked []Deed
	// Changed 说你后来改过这条自动化，这次试的是改之前的。
	Changed bool
}

// Deed 是试的时候看了、或者本来会做的一件事。
type Deed struct {
	Do      string // 写、运行、用
	What    string // 哪个文件，哪条命令
	More    string // 要写什么，带了哪些参数
	Command bool   // What 是一条命令
}

// Book 是一头鲸鱼的例行任务。
type Book interface {
	Routines(whale int64) []Routine
	Watch(fn func()) (stop func())
	Create(whale int64, s Spec) (Routine, error)
	// Take 照你改好的样子收下鲸鱼的一条建议，paused 是先停着，等你启用。Decline 是不用了，它不会再提。
	Take(offer int64, s Spec, paused bool) (Routine, error)
	Decline(offer int64) error
	// Update 整个换掉，新的时间从这会儿算起。
	Update(id int64, s Spec) error
	// SetPaused 停着的时候错过的，恢复以后不补。连着没做成被停用的除外，补一次。
	SetPaused(id int64, on bool) error
	// Delete 连同每次的记录一起删。正在做的那次接着做完。
	Delete(id int64) error
	// RunNow 现在就做一次，停着的也行，原来的时间不变。提醒没有这一说。
	RunNow(id int64) error
	// Draft 同 Create，建好了先停着，等你启用。
	Draft(whale int64, s Spec) (Routine, error)
	// Try 现在就试一次，只看不动，停着的也行。一头鲸鱼同时只试一件。提醒没有这一说。
	Try(id int64) error
	// StopTrial 停下试着的那一次。
	StopTrial(id, trial int64) error
	// Tried 是最近试的那一次，没试过是 nil。
	Tried(id int64) (*Trial, error)
	// Runs 是每次的记录，新的在前。
	Runs(id int64) ([]Run, error)
}
