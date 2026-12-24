package tools_test

import (
	"context"
	"sync"

	"github.com/liustack/mywhale/tools"
)

type call struct {
	Method string
	Caller tools.Caller
	Arg    any
}

// fake records every call and answers with what the test put in.
type fake struct {
	mu    sync.Mutex
	calls []call
	err   error

	memories []tools.Memory
	written  tools.MemoryResult
	messages []tools.Message
	task     tools.Task
	tasks    []tools.Task
}

func (f *fake) record(method string, c tools.Caller, arg any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{method, c, arg})
	return f.err
}

func (f *fake) SearchMemory(_ context.Context, c tools.Caller, q tools.MemoryQuery) ([]tools.Memory, error) {
	return f.memories, f.record("SearchMemory", c, q)
}

func (f *fake) WriteMemory(_ context.Context, c tools.Caller, d tools.MemoryDraft) (tools.MemoryResult, error) {
	return f.written, f.record("WriteMemory", c, d)
}

func (f *fake) UpdateMemory(_ context.Context, c tools.Caller, u tools.MemoryChange) (tools.MemoryResult, error) {
	return f.written, f.record("UpdateMemory", c, u)
}

func (f *fake) SearchHistory(_ context.Context, c tools.Caller, q tools.HistoryQuery) ([]tools.Message, error) {
	return f.messages, f.record("SearchHistory", c, q)
}

func (f *fake) ReadHistory(_ context.Context, c tools.Caller, w tools.HistoryWindow) ([]tools.Message, error) {
	return f.messages, f.record("ReadHistory", c, w)
}

func (f *fake) StartTask(_ context.Context, c tools.Caller, n tools.NewTask) (tools.Task, error) {
	return f.task, f.record("StartTask", c, n)
}

func (f *fake) ListTasks(_ context.Context, c tools.Caller) ([]tools.Task, error) {
	return f.tasks, f.record("ListTasks", c, nil)
}

func (f *fake) ReportProgress(_ context.Context, c tools.Caller, note string) error {
	return f.record("ReportProgress", c, note)
}

func (f *fake) FinishTask(_ context.Context, c tools.Caller, x tools.TaskFinish) (tools.Task, error) {
	return f.task, f.record("FinishTask", c, x)
}
