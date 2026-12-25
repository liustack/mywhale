package live

import (
	"errors"

	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/tasks"
)

// 引擎第二轮才有长活、例行任务和产物。在那之前这三样是空的：界面上没有这几组东西，
// 不是出错，也不是假数据。引擎有了哪样，就把对应的这一个换成 *Live 上的翻译，
// 在 Services 里换上，再到 talk.project 里把那种消息翻成卡片。

var errNotYet = errors.New("还没有这个")

type noTasks struct{}

func (noTasks) Tasks(int64) []tasks.Task      { return nil }
func (noTasks) Task(int64) (tasks.Task, bool) { return tasks.Task{}, false }
func (noTasks) Watch(func()) (stop func())    { return func() {} }
func (noTasks) Stop(int64) error              { return errNotYet }
func (noTasks) Accept(int64) error            { return errNotYet }
func (noTasks) Return(int64) error            { return errNotYet }

type noRoutines struct{}

func (noRoutines) Routines(int64) []routines.Routine { return nil }
func (noRoutines) Watch(func()) (stop func())        { return func() {} }
func (noRoutines) SetPaused(int64, bool) error       { return errNotYet }
func (noRoutines) RunNow(int64) error                { return errNotYet }

type noFiles struct{}

func (noFiles) Files(int64) []artifacts.File { return nil }
func (noFiles) Watch(func()) (stop func())   { return func() {} }
func (noFiles) Open(int64) error             { return errNotYet }
func (noFiles) Reveal(int64) error           { return errNotYet }
