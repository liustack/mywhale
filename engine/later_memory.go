package engine

import (
	"context"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/tools"
)

// Until memory is built, its tools say so.

const noMemory = tools.Refusal("Memory is not available yet.")

type backend struct {
	notYet
	e *Engine
}

func (backend) SearchMemory(context.Context, tools.Caller, tools.MemoryQuery) ([]tools.Memory, error) {
	return nil, noMemory
}

func (backend) WriteMemory(context.Context, tools.Caller, tools.MemoryDraft) (tools.MemoryResult, error) {
	return tools.MemoryResult{}, noMemory
}

func (backend) UpdateMemory(context.Context, tools.Caller, tools.MemoryChange) (tools.MemoryResult, error) {
	return tools.MemoryResult{}, noMemory
}

func (backend) SearchHistory(context.Context, tools.Caller, tools.HistoryQuery) ([]tools.Message, error) {
	return nil, noMemory
}

func (backend) ReadHistory(context.Context, tools.Caller, tools.HistoryWindow) ([]tools.Message, error) {
	return nil, noMemory
}

func (c *conversation) showMemories() {}

const Profile = memory.Profile
