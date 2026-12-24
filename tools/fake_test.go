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
