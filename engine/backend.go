package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// backend does what the whales ask for through tools. It is called on the
// goroutines of the tool server.
type backend struct{ e *Engine }

var _ tools.Backend = backend{}

func (b backend) SearchMemory(ctx context.Context, c tools.Caller, q tools.MemoryQuery) ([]tools.Memory, error) {
	hits, err := b.e.memories.Search(ctx, c.WhaleID, q.Query, q.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]tools.Memory, len(hits))
	for i, h := range hits {
		out[i] = toolMemory(h.Memory)
	}
	return out, nil
}

func (b backend) WriteMemory(ctx context.Context, c tools.Caller, d tools.MemoryDraft) (tools.MemoryResult, error) {
	ev, err := b.e.evidence(ctx, c, "memory_write")
	if err != nil {
		return tools.MemoryResult{}, err
	}
	owner := c.WhaleID
	if d.AboutUser {
		owner = memory.Profile
	}
	res, err := b.store(ev).Write(ctx, memory.Draft{
		WhaleID: owner, Kind: memory.Kind(d.Kind), Content: d.Content, Quote: d.Quote,
		Resident: d.Resident, Importance: d.Importance, Replaces: d.Replaces,
	}, ev)
	if err != nil {
		return tools.MemoryResult{}, b.refusal(ctx, err, d.Replaces)
	}
	b.e.memoriesChanged(d.AboutUser, c.WhaleID)
	return tools.MemoryResult{Memory: toolMemory(res.Memory), NotResident: string(res.Demoted), Replaced: d.Replaces}, nil
}

func (b backend) UpdateMemory(ctx context.Context, c tools.Caller, u tools.MemoryChange) (tools.MemoryResult, error) {
	ev, err := b.e.evidence(ctx, c, "memory_update")
	if err != nil {
		return tools.MemoryResult{}, err
	}
	s := b.store(ev)
	var demoted memory.Demotion
	switch u.Action {
	case "edit":
		var res memory.Result
		res, err = s.Revise(ctx, u.ID, u.Content, ev)
		demoted = res.Demoted
	case "delete":
		err = s.WhaleDelete(ctx, u.ID, ev)
	case "restore":
		err = s.WhaleRestore(ctx, u.ID, ev)
	case "pin", "unpin":
		err = s.WhaleSetResident(ctx, u.ID, u.Action == "pin", ev)
	default:
		err = fmt.Errorf("engine: unknown memory action %q", u.Action)
	}
	if err != nil {
		return tools.MemoryResult{}, b.refusal(ctx, err, u.ID)
	}
	m, err := s.Get(ctx, u.ID)
	if err != nil {
		return tools.MemoryResult{}, err
	}
	b.e.memoriesChanged(m.WhaleID == memory.Profile, c.WhaleID)
	return tools.MemoryResult{Memory: toolMemory(m), NotResident: string(demoted)}, nil
}

// store is the batch of a round of tidying up while one is under way. A long
// task or a thread that works meanwhile is no part of it.
func (b backend) store(ev memory.Evidence) *memory.Store {
	if ev.Task != 0 || ev.Thread != 0 {
		return b.e.memories
	}
	return b.e.memoryStore(ev.Speaker)
}

// memoryStore is where a whale writes: the batch of a round under way, or else
// the store itself.
func (e *Engine) memoryStore(whaleID int64) *memory.Store {
	if s, ok := e.batches.Load(whaleID); ok {
		return s.(*memory.Store)
	}
	return e.memories
}

func toolMemory(m memory.Memory) tools.Memory {
	return tools.Memory{
		ID: m.ID, Kind: string(m.Kind), Content: m.Content, Profile: m.WhaleID == memory.Profile,
		Origin: string(m.Origin), Resident: m.Resident, Updated: m.UpdatedAt,
	}
}

// refusal turns a rule of memory into what the whale should do about it. Any
// other error is ours and stays with us. id is the memory it named.
func (b backend) refusal(ctx context.Context, err error, id int64) error {
	var over *memory.BudgetError
	switch {
	case errors.As(err, &over):
		whose := "Your resident memories"
		if over.WhaleID == memory.Profile {
			whose = "The resident memories about the user"
		}
		return refuse("%s are full: %d of %d characters are used and this needs %d. Merge or unpin some with memory_update first, or save this one without resident.",
			whose, over.Used, over.Budget, over.Need)
	case errors.Is(err, memory.ErrExternalSeen):
		return refuse("You have read outside content since the user last spoke, so memory #%d, which the user said or confirmed, stays as it is. Tell the user what you would change. Once they answer you can do it.", id)
	case errors.Is(err, memory.ErrNotFound), errors.Is(err, memory.ErrNotYours):
		return refuse("You have no memory #%d. Look up the right number with memory_search.", id)
	case errors.Is(err, memory.ErrSuperseded):
		m, getErr := b.e.memories.Get(ctx, id)
		if getErr != nil {
			return getErr
		}
		return refuse("Memory #%d was replaced by #%d. Change that one instead.", id, m.SupersededBy)
	case errors.Is(err, memory.ErrDeleted):
		return refuse("Memory #%d is deleted. Bring it back with memory_update and action restore first, or write a new one.", id)
	case errors.Is(err, memory.ErrNotDeleted):
		return refuse("Memory #%d is not deleted, there is nothing to restore.", id)
	case errors.Is(err, memory.ErrUnconfirmed):
		return refuse("Memory #%d would become resident on your inference alone. Ask the user, and save it with their exact words in quote.", id)
	case errors.Is(err, memory.ErrExternal):
		return refuse("Memory #%d came from outside content and can never be resident. If the user says it themselves, write a new one with their words in quote.", id)
	case errors.Is(err, memory.ErrOtherOwner):
		return refuse("Memory #%d and the new one must both be about the user or both be your own. Set about_user to match, or leave out replaces.", id)
	case errors.Is(err, memory.ErrEmptyContent):
		return refuse("content is empty. Say what to remember.")
	}
	return err
}

func refuse(format string, a ...any) error { return tools.Refusal(fmt.Sprintf(format, a...)) }

// spoken are the kinds of message that hold what somebody said.
var spoken = []whale.Kind{whale.KindUser, whale.KindWhale, whale.KindHandoff}

func (b backend) SearchHistory(ctx context.Context, c tools.Caller, q tools.HistoryQuery) ([]tools.Message, error) {
	view, err := b.e.lookout(ctx, c, "history_search")
	if err != nil {
		return nil, err
	}
	hits, err := b.e.whales.Search(ctx, whale.SearchQuery{
		Text: q.Query, WhaleID: c.WhaleID, View: &view, Kinds: spoken, Since: q.From, Until: q.Before, Limit: q.Limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]tools.Message, len(hits))
	for i, h := range hits {
		out[i] = toolMessage(h.Message)
	}
	return out, nil
}

func (b backend) ReadHistory(ctx context.Context, c tools.Caller, w tools.HistoryWindow) ([]tools.Message, error) {
	view, err := b.e.lookout(ctx, c, "history_read")
	if err != nil {
		return nil, err
	}
	m, err := b.e.whales.Message(ctx, w.ID)
	sees := err == nil && m.WhaleID == c.WhaleID && said(m)
	if sees {
		sees, err = b.e.whales.Sees(ctx, view, m)
	}
	if errors.Is(err, whale.ErrMessageNotFound) || err == nil && !sees {
		return nil, refuse("There is no message #%d in your conversation. Take the number from history_search.", w.ID)
	}
	if err != nil {
		return nil, err
	}
	// What the chat went on to say after the message a thread is under.
	later := func(x whale.Message) bool {
		return view.ThreadID != 0 && x.ThreadID != view.ThreadID && x.ID > view.ThreadID
	}
	// Only what was said counts, or a few tool calls would push it all out.
	collect := func(page func(from int64) ([]whale.Message, error), last func([]whale.Message) int64) ([]whale.Message, error) {
		var out []whale.Message
		from := m.ID
		for len(out) < w.Around {
			ms, err := page(from)
			if err != nil || len(ms) == 0 {
				return out, err
			}
			from = last(ms)
			for _, m := range ms {
				if later(m) {
					return out, nil
				}
				if said(m) {
					out = append(out, m)
				}
			}
		}
		return out, nil
	}
	const pageSize = 50
	var before []whale.Message
	_, err = collect(func(from int64) ([]whale.Message, error) {
		ms, err := b.e.whales.Before(ctx, c.WhaleID, m.ThreadID, from, pageSize)
		var kept []whale.Message
		for _, m := range ms {
			if said(m) {
				kept = append(kept, m)
			}
		}
		before = append(kept, before...)
		return ms, err
	}, func(ms []whale.Message) int64 { return ms[0].ID })
	if err != nil {
		return nil, err
	}
	after, err := collect(func(from int64) ([]whale.Message, error) {
		return b.e.whales.After(ctx, c.WhaleID, m.ThreadID, from, pageSize)
	}, func(ms []whale.Message) int64 { return ms[len(ms)-1].ID })
	if err != nil {
		return nil, err
	}
	var out []tools.Message
	for _, m := range before[max(0, len(before)-w.Around):] {
		out = append(out, toolMessage(m))
	}
	out = append(out, toolMessage(m))
	for _, m := range after[:min(len(after), w.Around)] {
		out = append(out, toolMessage(m))
	}
	return out, nil
}

func said(m whale.Message) bool {
	return m.Body != "" && (m.Kind == whale.KindUser || m.Kind == whale.KindWhale || m.Kind == whale.KindHandoff)
}

func toolMessage(m whale.Message) tools.Message {
	out := tools.Message{ID: m.ID, FromUser: m.Kind == whale.KindUser, Text: m.Body, At: m.CreatedAt}
	var h Handoff
	if m.Kind == whale.KindHandoff && json.Unmarshal(m.Data, &h) == nil {
		switch {
		case h.IsAnswer:
			out.Author, out.Text = h.To.Name, replyText(h)
		case h.From.ID != m.WhaleID:
			out.Author = h.From.Name
		}
	}
	return out
}
