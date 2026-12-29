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
	raw   string // the arguments of the last WriteMemory

	memories []tools.FoundMemory
	opened   tools.Memory
	written  tools.MemoryResult
	passages []tools.Passage
	messages []tools.Message
	task     tools.Task
	tasks    []tools.Task
	ended    string
	routine  tools.Routine
	routines []tools.Routine
	whales   []tools.Whale
	self     tools.Self
	trashed  []tools.Trashed
	trash    func(ctx context.Context) error // nil for nothing to wait for
	pages    []tools.PageLook
	page     tools.PageLook

	connection tools.Connection
}

func (f *fake) record(method string, c tools.Caller, arg any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{method, c, arg})
	return f.err
}

func (f *fake) SearchMemory(_ context.Context, c tools.Caller, q tools.MemoryQuery) ([]tools.FoundMemory, error) {
	return f.memories, f.record("SearchMemory", c, q)
}

func (f *fake) OpenMemory(_ context.Context, c tools.Caller, id int64) (tools.Memory, error) {
	return f.opened, f.record("OpenMemory", c, id)
}

func (f *fake) WriteMemory(ctx context.Context, c tools.Caller, d tools.MemoryDraft) (tools.MemoryResult, error) {
	f.raw = string(tools.Arguments(ctx))
	return f.written, f.record("WriteMemory", c, d)
}

func (f *fake) UpdateMemory(_ context.Context, c tools.Caller, u tools.MemoryChange) (tools.MemoryResult, error) {
	return f.written, f.record("UpdateMemory", c, u)
}

func (f *fake) SearchHistory(_ context.Context, c tools.Caller, q tools.HistoryQuery) ([]tools.Passage, error) {
	return f.passages, f.record("SearchHistory", c, q)
}

func (f *fake) ReadHistory(_ context.Context, c tools.Caller, w tools.HistoryWindow) ([]tools.Message, error) {
	return f.messages, f.record("ReadHistory", c, w)
}

func (f *fake) StartTask(_ context.Context, c tools.Caller, n tools.NewTask) (tools.Task, error) {
	return f.task, f.record("StartTask", c, n)
}

func (f *fake) StopTask(_ context.Context, c tools.Caller, id int64) (string, error) {
	return f.ended, f.record("StopTask", c, id)
}

func (f *fake) ListTasks(_ context.Context, c tools.Caller) ([]tools.Task, error) {
	return f.tasks, f.record("ListTasks", c, nil)
}

func (f *fake) ReportProgress(_ context.Context, c tools.Caller, note string) error {
	return f.record("ReportProgress", c, note)
}

func (f *fake) AnswerTask(_ context.Context, c tools.Caller, a tools.TaskAnswer) error {
	return f.record("AnswerTask", c, a)
}

func (f *fake) StayQuiet(_ context.Context, c tools.Caller, why tools.Quiet) error {
	return f.record("StayQuiet", c, why)
}

func (f *fake) FinishTask(_ context.Context, c tools.Caller, x tools.TaskFinish) (tools.Task, error) {
	return f.task, f.record("FinishTask", c, x)
}

func (f *fake) CreateRoutine(_ context.Context, c tools.Caller, r tools.RoutineSpec) (tools.Routine, error) {
	return f.routine, f.record("CreateRoutine", c, r)
}

func (f *fake) FollowUp(_ context.Context, c tools.Caller, x tools.FollowUp) (tools.Routine, error) {
	return f.routine, f.record("FollowUp", c, x)
}

func (f *fake) ListRoutines(_ context.Context, c tools.Caller) ([]tools.Routine, error) {
	return f.routines, f.record("ListRoutines", c, nil)
}

func (f *fake) UpdateRoutine(_ context.Context, c tools.Caller, r tools.RoutineChange) (tools.Routine, error) {
	return f.routine, f.record("UpdateRoutine", c, r)
}

func (f *fake) DeleteRoutine(_ context.Context, c tools.Caller, id int64) error {
	return f.record("DeleteRoutine", c, id)
}

func (f *fake) ProposeRoutine(_ context.Context, c tools.Caller, p tools.RoutineProposal) error {
	return f.record("ProposeRoutine", c, p)
}

func (f *fake) RunRoutine(_ context.Context, c tools.Caller, id int64) error {
	return f.record("RunRoutine", c, id)
}

func (f *fake) ListWhales(_ context.Context, c tools.Caller) ([]tools.Whale, error) {
	return f.whales, f.record("ListWhales", c, nil)
}

func (f *fake) AskWhale(_ context.Context, c tools.Caller, a tools.Ask) error {
	return f.record("AskWhale", c, a)
}

func (f *fake) TakeOn(_ context.Context, c tools.Caller, m tools.Matter) (tools.Self, error) {
	return f.self, f.record("TakeOn", c, m)
}

func (f *fake) ProposeReached(_ context.Context, c tools.Caller, r tools.Reached) error {
	return f.record("ProposeReached", c, r)
}

func (f *fake) SayStuck(_ context.Context, c tools.Caller, s tools.Stuck) error {
	return f.record("SayStuck", c, s)
}

func (f *fake) ProposeWhale(_ context.Context, c tools.Caller, p tools.Proposal) error {
	return f.record("ProposeWhale", c, p)
}

func (f *fake) Present(_ context.Context, c tools.Caller, d tools.Delivery) ([]tools.PageLook, error) {
	return f.pages, f.record("Present", c, d)
}

func (f *fake) CheckPage(_ context.Context, c tools.Caller, path string) (tools.PageLook, error) {
	return f.page, f.record("CheckPage", c, path)
}

func (f *fake) Trash(ctx context.Context, c tools.Caller, paths []string) ([]tools.Trashed, error) {
	if f.trash != nil {
		if err := f.trash(ctx); err != nil {
			return nil, err
		}
	}
	return f.trashed, f.record("Trash", c, paths)
}

func (f *fake) RequestFolder(_ context.Context, c tools.Caller, r tools.FolderRequest) error {
	return f.record("RequestFolder", c, r)
}

func (f *fake) OfferConnection(_ context.Context, c tools.Caller, which string) (tools.Connection, error) {
	return f.connection, f.record("OfferConnection", c, which)
}

func (f *fake) WakeTask(_ context.Context, c tools.Caller, w tools.TaskWake) (tools.Task, error) {
	return f.task, f.record("WakeTask", c, w)
}

func (f *fake) Hold(_ context.Context, c tools.Caller, h tools.Held) error {
	return f.record("Hold", c, h)
}
