// Package pending 是「需要你的」：所有鲸鱼要你批准、回答、验收的事，收在一处。
package pending

import (
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/tasks"
)

// Item 是「需要你的」里的一件事。Request、Question、Task 三个里只有一个不是 nil。
type Item struct {
	ID       int64
	Whale    int64
	Entry    int64 // 在对话里的哪一条，后台任务里的事指它那张卡片
	In       int64 // 是哪个后台任务里的事，0 是对话里的
	At       time.Time
	Request  *approvals.Request
	Question *approvals.Question
	Task     *tasks.Task
}

// Tray 是要你处理的全部事情，等得最久的在前。
type Tray interface {
	Items() []Item
	Watch(fn func()) (stop func())
}
