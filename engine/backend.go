package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/liustack/sqlite/search"

	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// backend does what the whales ask for through tools. It is called on the
// goroutines of the tool server.
type backend struct{ e *Engine }

var _ tools.Backend = backend{}

func (b backend) SearchMemory(ctx context.Context, c tools.Caller, q tools.MemoryQuery) ([]tools.FoundMemory, error) {
	find := func(text string, limit int) ([]tools.FoundMemory, error) {
		hits, err := b.e.memories.Search(ctx, c.WhaleID, text, limit)
		out := make([]tools.FoundMemory, len(hits))
		for i, h := range hits {
			out[i] = tools.FoundMemory{Memory: toolMemory(h.Memory), Fit: fit(h.Match, h.OtherForm, h.ByAlias)}
		}
		return out, err
	}
	lists, joint, err := searchAll(q.Query, q.Also, find)
	if err != nil {
		return nil, err
	}
	var out []tools.FoundMemory
	for _, f := range merged(lists, joint, q.Limit, false,
		func(m tools.FoundMemory) int64 { return m.ID }, func(m tools.FoundMemory) tools.Fit { return m.Fit }) {
		f.Item.Fit = f.Fit
		out = append(out, f.Item)
	}
	return out, nil
}

func fit(m search.Match, otherForm, byAlias bool) tools.Fit {
	switch {
	case m != search.Phrase && m != search.All:
		return tools.SomeWords
	case byAlias:
		return tools.ByAlias
	case otherForm:
		return tools.OtherForm
	}
	return tools.AsTyped
}

func (b backend) WriteMemory(ctx context.Context, c tools.Caller, d tools.MemoryDraft) (tools.MemoryResult, error) {
	ev, at, err := b.e.remembers(ctx, c, "memory_write")
	if err != nil {
		return tools.MemoryResult{}, err
	}
	if d.Full != "" && ev.InFront {
		said, err := b.e.pressed(ctx, ev.MessageID)
		if err != nil {
			return tools.MemoryResult{}, err
		}
		d.Quote = cmp.Or(said, d.Quote)
	}
	owner := c.WhaleID
	if d.AboutUser {
		owner = memory.Profile
	}
	// Before the write, so that the new one is not among them. They are only a
	// hint: when they cannot be looked up the memory is saved all the same.
	near, err := b.e.memories.Near(ctx, owner, d.Content)
	if err != nil {
		b.e.log(fmt.Errorf("engine: whale %d: memories close to a new one: %w", c.WhaleID, err))
	}
	draft := memory.Draft{
		WhaleID: owner, Kind: memory.Kind(d.Kind), Content: d.Content, Aliases: d.Aliases, Quote: d.Quote,
		Resident:    d.Resident != nil && *d.Resident,
		NotResident: d.Resident != nil && !*d.Resident,
		Importance:  d.Importance, Replaces: d.Replaces, Job: d.Job, Full: d.Full,
	}
	res, err := b.e.memoryStore(ev.Speaker).Write(ctx, draft, ev)
	if errors.Is(err, memory.ErrNotAgreed) {
		return b.offerWay(ctx, at, draft, ev, d.NotLike)
	}
	if err != nil {
		return tools.MemoryResult{}, b.refusal(ctx, err, d.Replaces)
	}
	if !res.Known {
		b.e.memoriesChanged(d.AboutUser, c.WhaleID)
	}
	if len(res.Dropped) > 0 {
		main, err := b.e.conversation(c.WhaleID)
		if err != nil {
			return tools.MemoryResult{}, err
		}
		main.post(func() {
			for _, id := range res.Dropped {
				main.wayChanged(id)
			}
		})
	}
	out := tools.MemoryResult{
		Memory: toolMemory(res.Memory), NotResident: string(res.Demoted),
		Replaced: res.Replaced, Known: res.Known,
	}
	for _, m := range near {
		if !res.Known && !slices.Contains(res.Replaced, m.ID) {
			out.Near = append(out.Near, toolMemory(m))
		}
	}
	return out, nil
}

func (b backend) UpdateMemory(ctx context.Context, c tools.Caller, u tools.MemoryChange) (tools.MemoryResult, error) {
	ev, _, err := b.e.remembers(ctx, c, "memory_update")
	if err != nil {
		return tools.MemoryResult{}, err
	}
	s := b.e.memoryStore(ev.Speaker)
	var demoted memory.Demotion
	switch u.Action {
	case "edit":
		var res memory.Result
		res, err = s.Revise(ctx, u.ID, u.Content, ev)
		demoted = res.Demoted
	case "delete":
		if err = b.mayForget(ctx, c.WhaleID, u.ID); err == nil {
			err = s.WhaleDelete(ctx, u.ID, ev)
		}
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

// mayForget keeps a round of tidying up from deleting how a job is done: nobody
// watches it, and it says nothing of this in the chat.
func (b backend) mayForget(ctx context.Context, whaleID, id int64) error {
	if _, tidying := b.e.batches.Load(whaleID); !tidying {
		return nil
	}
	switch m, err := b.e.memories.Get(ctx, id); {
	case err != nil:
		return err
	case m.Full != "":
		return notWhileTidying
	}
	return nil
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
		Origin: string(m.Origin), Resident: m.Resident, Updated: m.UpdatedAt, HasFull: m.Full != "",
	}
}

// refusal turns a rule of memory into what the whale should do about it. Any
// other error is ours and stays with us. id is the memory it named.
func (b backend) refusal(ctx context.Context, err error, id int64) error {
	var over *memory.BudgetError
	var replace *memory.ReplaceError
	var known *memory.JobError
	if errors.As(err, &replace) {
		id = replace.MemoryID
	}
	switch {
	case errors.As(err, &over):
		whose := "Your resident memories"
		if over.WhaleID == memory.Profile {
			whose = "The resident memories about the user"
		}
		return refuse("%s are full: %d of %d characters are used and this needs %d. Merge or unpin some with memory_update first, or save this one with resident false.",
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
	case errors.Is(err, memory.ErrUnconfirmed) && replace != nil:
		return refuse("Memory #%d is resident, and your inference alone cannot take its place. Ask the user, and save it with their exact words in quote.", id)
	case errors.Is(err, memory.ErrUnconfirmed):
		return refuse("Memory #%d would become resident on your inference alone. Ask the user, and save it with their exact words in quote.", id)
	case errors.Is(err, memory.ErrExternal):
		return refuse("Memory #%d came from outside content and can never be resident. If the user says it themselves, write a new one with their words in quote.", id)
	case errors.Is(err, memory.ErrOtherOwner):
		return refuse("Memory #%d and the new one must both be about the user or both be your own. Set about_user to match, or leave out replaces.", id)
	case errors.As(err, &known):
		m, getErr := b.e.memories.Get(ctx, known.MemoryID)
		if getErr != nil {
			return getErr
		}
		return refuse("There is an agreement about that job already, #%d, %q. Open it with memory_search, and give the whole new text with %d in replaces. Do not make a second one.", m.ID, oneLine(m.Content), m.ID)
	case errors.Is(err, memory.ErrHasFull):
		return refuse("Memory #%d has a full text, which this would lose. Open it with memory_search, and call memory_write with the line, the job and the whole new text, and %d in replaces.", id, id)
	case errors.Is(err, memory.ErrNoFull):
		return refuse("Memory #%d has no full text. The line is all there is of it.", id)
	case errors.Is(err, memory.ErrFullTooLong):
		return refuse("full is too long, the limit is %d bytes. Leave out what does not change how the job is done.", memory.MaxFull)
	case errors.Is(err, memory.ErrOfferOpen):
		return refuse("Not saved, and not asked. The user has a suggestion of yours to look at already. Do not make another before they have said something to it.")
	case errors.Is(err, memory.ErrOfferDeclined):
		return refuse("Not saved, and not asked. The user turned that down before. Do not suggest it again.")
	case errors.Is(err, memory.ErrEmptyContent):
		return refuse("content is empty. Say what to remember.")
	}
	return err
}

func refuse(format string, a ...any) error { return tools.Refusal(fmt.Sprintf(format, a...)) }

// spoken are the kinds of message that hold what somebody said.
var spoken = []whale.Kind{whale.KindUser, whale.KindWhale, whale.KindHandoff}

// Around the first few results of a search a whale is shown what was said: the
// answer is often in the message next to the one that matches.
const (
	searchWithContext = 3
	searchContext     = 2
)

func (b backend) SearchHistory(ctx context.Context, c tools.Caller, q tools.HistoryQuery) ([]tools.Passage, error) {
	// What the user has just said is in front of the whale. It would come first,
	// as the whale takes its words from there. A long task has not read it.
	at, err := b.e.locate(ctx, c, "history_search")
	if err != nil && err != outOfTurn {
		return nil, err
	}
	lists, joint, err := searchAll(q.Query, q.Also, func(text string, limit int) ([]whale.SearchResult, error) {
		return b.e.whales.Search(ctx, whale.SearchQuery{
			Text: text, WhaleID: c.WhaleID, Kinds: spoken, Since: q.From, Until: q.Before, Best: !q.Newest, Current: true, Without: at.heard, Limit: limit, Excerpt: tools.SearchExcerpt,
		})
	})
	if err != nil {
		return nil, err
	}
	hits := merged(lists, joint, q.Limit, q.Newest,
		func(h whale.SearchResult) int64 { return h.Message.ID }, func(h whale.SearchResult) tools.Fit { return fit(h.Match, h.OtherForm, false) })
	results := map[int64]tools.Line{}
	for _, h := range hits {
		results[h.Item.Message.ID] = hitLine(h.Item, h.Fit)
	}
	var out []tools.Passage
	for i, found := range hits {
		h := found.Item
		if i >= searchWithContext && slices.ContainsFunc(out, func(p tools.Passage) bool { return p.Has(h.Message.ID) }) {
			continue
		}
		p := tools.Passage{results[h.Message.ID]}
		if i < searchWithContext {
			before, after, err := b.around(ctx, h.Message, searchContext, func(m whale.Message) bool {
				return m.ReplacedBy != 0 || slices.Contains(at.heard, m.ID)
			})
			if err != nil {
				return nil, err
			}
			p = nil
			for _, m := range slices.Concat(before, []whale.Message{h.Message}, after) {
				l, ok := results[m.ID]
				if !ok {
					l = tools.Line{Message: toolMessage(m)}
				}
				p = append(p, l)
			}
		}
		out = join(out, p)
	}
	return out, nil
}

// join adds a passage, or makes it one with those it overlaps.
func join(all []tools.Passage, p tools.Passage) []tools.Passage {
	first := len(all)
	var out []tools.Passage
	for _, old := range all {
		if !slices.ContainsFunc(old, func(l tools.Line) bool { return p.Has(l.ID) }) {
			out = append(out, old)
			continue
		}
		first = min(first, len(out))
		for _, l := range old {
			if !p.Has(l.ID) {
				p = append(p, l)
			}
		}
	}
	slices.SortFunc(p, func(a, b tools.Line) int { return cmp.Compare(a.ID, b.ID) })
	return slices.Insert(out, min(first, len(out)), p)
}

// hitLine is a result of a search, with the part that matches of a long one.
func hitLine(h whale.SearchResult, f tools.Fit) tools.Line {
	l := tools.Line{Message: toolMessage(h.Message), Hit: true, Fit: f}
	if utf8.RuneCountInString(h.Message.Body) <= tools.SearchExcerpt {
		return l
	}
	l.Text, l.Part = "", true
	for _, p := range h.Snippet {
		l.Text += p.Text
	}
	return l
}

func (b backend) ReadHistory(ctx context.Context, c tools.Caller, w tools.HistoryWindow) ([]tools.Message, error) {
	m, err := b.e.whales.Message(ctx, w.ID)
	if errors.Is(err, whale.ErrMessageNotFound) || err == nil && (m.WhaleID != c.WhaleID || !said(m)) {
		return nil, refuse("There is no message #%d in your conversation. Take the number from history_search.", w.ID)
	}
	if err != nil {
		return nil, err
	}
	before, after, err := b.around(ctx, m, w.Around, func(whale.Message) bool { return false })
	if err != nil {
		return nil, err
	}
	var out []tools.Message
	for _, m := range slices.Concat(before, []whale.Message{m}, after) {
		out = append(out, toolMessage(m))
	}
	return out, nil
}

// around gives the n messages on each side of one, oldest first, from where it
// was said: the chat, or the log of the same card. Only what was said counts,
// or a few tool calls would push it all out, and no reply in progress. Neither
// do those to drop.
func (b backend) around(ctx context.Context, m whale.Message, n int, drop func(whale.Message) bool) (before, after []whale.Message, err error) {
	const pageSize = 50
	other := func(m whale.Message) bool { return !said(m) || m.State == whale.StateStreaming || drop(m) }
	for from := m.ID; len(before) < n; {
		page, err := b.e.whales.Before(ctx, m.WhaleID, m.CardID, from, pageSize)
		if err != nil {
			return nil, nil, err
		}
		if len(page) == 0 {
			break
		}
		from = page[0].ID
		before = append(slices.DeleteFunc(page, other), before...)
	}
	for from := m.ID; len(after) < n; {
		page, err := b.e.whales.After(ctx, m.WhaleID, m.CardID, from, pageSize)
		if err != nil {
			return nil, nil, err
		}
		if len(page) == 0 {
			break
		}
		from = page[len(page)-1].ID
		after = append(after, slices.DeleteFunc(page, other)...)
	}
	return before[max(0, len(before)-n):], after[:min(len(after), n)], nil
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
