// Package app 是窗口和界面。界面要的数据和动作都从 Services 里的小接口来，
// 真引擎和演示用的假数据各实现一份。
package app

import (
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/browse"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/pages"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/spending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/app/whales"
)

// Services 是界面依赖的全部东西。
type Services struct {
	Whales        whales.Pod
	Conversations chat.Conversations
	Desk          approvals.Desk
	Pending       pending.Tray
	Digest        pending.Digest // 小鲸对话底下的卡片
	Tasks         tasks.Board
	Memories      memories.Book
	Routines      routines.Book
	Artifacts     artifacts.Shelf
	Folders       folders.Cabinet
	Spending      spending.Purse
	Notices       notices.Bell
	Models        models.Range
	Health        health.Monitor
	Updates       updates.Updater
	News          updates.News // 现在用的是哪一版，和这次打开时要说一次的更新结果
	Now           func() time.Time
	// Faults 把没有地方返回的错交给 fn，比如读不出对话、存不下草稿。可能来自任何协程。
	Faults func(fn func(error)) (stop func())

	Skills     skills.Library
	Connectors connectors.Rack
	Computer   computer.Switch
	Screen     computer.Desk
	Diaries    connectors.Diaries
	Browsers   browse.Windows
	Pages      pages.Looks
}
