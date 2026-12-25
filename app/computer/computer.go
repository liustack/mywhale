// Package computer 是让鲸鱼操作这台电脑：开关，和打开之前该让你知道的事。
package computer

// Permission 是 macOS 要你给的一种权限。
type Permission string

const (
	Accessibility   Permission = "accessibility"    // 辅助功能，点击和打字要它
	ScreenRecording Permission = "screen_recording" // 录屏与系统录音，看屏幕要它
)

// Use 是一头鲸鱼能不能操作这台电脑。默认关着。
type Use struct {
	On bool
	// Pending 是开关还没生效，要等所有鲸鱼都闲下来换上。
	Pending bool
	// Supported 是系统够新，不够新就开不了。Needs 是最低的 macOS 版本。
	Supported bool
	Needs     string

	// Helper 是真正动手的那个程序，权限要给它，不是给 mywhale。
	// 给没给，应用查不到：没给的话鲸鱼动手时会失败，它自己会在对话里说。
	Helper      string
	Permissions []Permission
	// AsksPerApp 是头一次动每个应用之前，对话里会问你。答应过的可以记住。
	AsksPerApp bool
	// RunsCode 是它靠自己写的代码来操作，应用一旦答应了，里面点哪里、填什么都不再问。
	RunsCode bool
}

// Switch 是操作电脑的开关。
type Switch interface {
	Computer(whale int64) Use
	Watch(fn func()) (stop func())
	Set(whale int64, on bool) error
	// OpenSettings 打开系统设置里给这种权限的那一页。
	OpenSettings(p Permission) error
}
