package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// Thread is what was said on the side about one message of a chat.
type Thread struct {
	RootID  int64 // the message it is under
	WhaleID int64
	Replies int // of both, without tools and notices
	Unread  int
	// The newest reply. All zero when there is none.
	LastID   int64
	LastKind Kind
	LastText string // on one line, see Whale.LastText
	Last     *Message
	LastAt   time.Time
	// Status is what the whale is up to in the thread. That of the whale is
	// about its chat.
	Status Status
}

var (
	// ErrNoThread refuses a message that no thread can be under: one that is in
	// a thread itself, a card, or a line of the application.
	ErrNoThread = whale.ErrBadThread
	// ErrRootUnfinished refuses a thread under a reply that is still written.
	ErrRootUnfinished = errors.New("engine: the message is still being written")
)

func newThread(e *Engine, whaleID, root int64) *conversation {
	c := newConversation(e, whaleID)
	c.thread = root
	return c
}

// chats gives the threads in memory, of one whale or of all for 0, in the order
// of their messages.
func (e *Engine) chats(whaleID int64) []*conversation {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []*conversation
	for _, c := range e.threads {
		if whaleID == 0 || c.whale == whaleID {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b *conversation) int { return cmp.Compare(a.thread, b.thread) })
	return out
}

// talk gives the conversation of a whale that a message is in: its chat, or the
// thread under a message of it. It waits for the chat and may not be called on
// the goroutine of one.
func (e *Engine) talk(ctx context.Context, whaleID, root int64) (*conversation, error) {
	main, err := e.conversation(whaleID)
	if err != nil || root == 0 {
		return main, err
	}
	if c := e.of(who{whale: whaleID, thread: root}); c != nil {
		return c, nil
	}
	var c *conversation
	// On the goroutine of the chat, so that a whale that is being deleted gets
	// no new thread.
	err = main.call(ctx, func() error {
		c, err = e.openThread(e.ctx, whaleID, root)
		return err
	})
	return c, err
}

// speaks gives the conversation a message is part of. For one of a long task it
// is the chat.
func (e *Engine) speaks(ctx context.Context, m whale.Message) (*conversation, error) {
	c, err := e.talk(ctx, m.WhaleID, m.ThreadID)
	if errors.Is(err, ErrNoThread) {
		return e.conversation(m.WhaleID)
	}
	return c, err
}

// openThread takes a thread into memory, if it is not there.
func (e *Engine) openThread(ctx context.Context, whaleID, root int64) (*conversation, error) {
	if c := e.of(who{whale: whaleID, thread: root}); c != nil {
		return c, nil
	}
	t, err := e.whales.Thread(ctx, root) // which also checks that there can be one
	if err != nil {
		return nil, err
	}
	m, err := e.whales.Message(ctx, root)
	if err != nil {
		return nil, err
	}
	switch {
	case t.WhaleID != whaleID:
		return nil, whale.ErrMessageNotFound
	case m.State == whale.StateStreaming:
		return nil, ErrRootUnfinished
	}
	if _, ok, err := e.store.progress(ctx, who{whale: whaleID, thread: root}); err != nil {
		return nil, err
	} else if !ok {
		last, err := e.memories.Cursor(ctx)
		if err != nil {
			return nil, err
		}
		if err := e.store.addThread(ctx, whaleID, root, last); err != nil {
			return nil, err
		}
	}
	c := newThread(e, whaleID, root)
	if err := c.load(ctx); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrClosed
	}
	e.threads[root] = c
	if e.started {
		e.running.Go(c.run)
	}
	return c, nil
}

// SendInThread is Send for the thread under a message. The first one opens it.
// The whale answers with what the chat was up to that message, and the chat
// does not learn what is said here.
func (e *Engine) SendInThread(ctx context.Context, root int64, o Outgoing) (Message, error) {
	c, err := e.thread(ctx, root)
	if err != nil {
		return Message{}, err
	}
	return c.send(ctx, o, 0)
}

func (e *Engine) thread(ctx context.Context, root int64) (*conversation, error) {
	m, err := e.whales.Message(ctx, root)
	if err != nil {
		return nil, err
	}
	if m.ThreadID != 0 {
		return nil, ErrNoThread
	}
	return e.talk(ctx, m.WhaleID, root)
}

// StopThread is Stop for a thread. The chat and other threads go on.
func (e *Engine) StopThread(ctx context.Context, root int64) error {
	c, err := e.thread(ctx, root)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		c.stop()
		c.publish()
		return nil
	})
}

// Threads lists the threads of a whale, the one with the newest reply first.
func (e *Engine) Threads(ctx context.Context, whaleID int64) ([]Thread, error) {
	all, err := e.whales.Threads(ctx, whaleID)
	if err != nil {
		return nil, err
	}
	out := make([]Thread, len(all))
	for i, t := range all {
		if out[i], err = e.viewThread(ctx, t); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Thread sums up the thread under a message. One nobody has opened is empty.
func (e *Engine) Thread(ctx context.Context, root int64) (Thread, error) {
	t, err := e.whales.Thread(ctx, root)
	if err != nil {
		return Thread{}, err
	}
	return e.viewThread(ctx, t)
}

func (e *Engine) viewThread(ctx context.Context, t whale.Thread) (out Thread, err error) {
	out = Thread{RootID: t.RootID, WhaleID: t.WhaleID, Replies: t.Replies, Unread: t.Unread,
		LastID: t.LastID, LastKind: t.LastKind, LastText: t.LastText, LastAt: t.LastAt, Status: Status{State: Idle}}
	if s, ok := e.threadStates.Load(t.RootID); ok {
		out.Status = s.(threadState).Status
	}
	if out.Last, err = e.unsaid(ctx, t.LastID, t.LastKind); out.Last != nil {
		out.LastText = ""
	}
	return out, err
}

// ThreadMessages gives the limit messages of a thread before one, or the newest
// for 0, oldest first.
func (e *Engine) ThreadMessages(ctx context.Context, root, before int64, limit int) ([]Message, error) {
	t, err := e.whales.Thread(ctx, root)
	if err != nil {
		return nil, err
	}
	return e.page(ctx, func() ([]whale.Message, error) { return e.whales.Before(ctx, t.WhaleID, root, before, limit) })
}

// ThreadMessagesAfter gives the limit messages of a thread after one, oldest
// first.
func (e *Engine) ThreadMessagesAfter(ctx context.Context, root, after int64, limit int) ([]Message, error) {
	t, err := e.whales.Thread(ctx, root)
	if err != nil {
		return nil, err
	}
	return e.page(ctx, func() ([]whale.Message, error) { return e.whales.After(ctx, t.WhaleID, root, after, limit) })
}

// MarkThreadRead says that the user has seen a thread up to a message.
func (e *Engine) MarkThreadRead(ctx context.Context, root, messageID int64) error {
	c, err := e.thread(ctx, root)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		if err := e.whales.MarkThreadRead(e.ctx, root, messageID); err != nil {
			return err
		}
		t, err := e.whales.Thread(e.ctx, root)
		if err != nil {
			return err
		}
		c.unseen = t.Unread > 0
		c.publish()
		c.threadChanged()
		e.events.emit(Event{Kind: WhalesChanged})
		return nil
	})
}

// threadState is what a thread is up to, for whoever is not its goroutine.
type threadState struct {
	whale int64
	Status
}

// publishThread tells the interface when the state of a thread has changed, and
// the chat, whose own state shows that something goes on in one.
func (c *conversation) publishThread() {
	s := c.currentStatus()
	_, known := c.e.threadStates.Load(c.thread)
	if known && sameStatus(s, c.status) {
		return
	}
	c.status = s
	c.e.threadStates.Store(c.thread, threadState{c.whale, s})
	c.threadChanged()
	if main := c.e.of(who{whale: c.whale}); main != nil {
		main.post(main.publish)
	}
}

// threadChanged tells how the thread looks from outside.
func (c *conversation) threadChanged() {
	t, err := c.e.Thread(c.e.ctx, c.thread)
	if err != nil {
		c.check(err)
		return
	}
	c.e.events.emit(Event{Kind: ThreadChanged, WhaleID: c.whale, ThreadID: c.thread, Thread: &t})
}

// pressing orders what threads can be up to, the one that wants the user first.
var pressing = []WhaleState{Waiting, Blocked, Working, Thinking, Done}

// threadsOf sums up what goes on in the threads of a whale, empty for nothing.
func (e *Engine) threadsOf(whaleID int64) WhaleState {
	best := len(pressing)
	e.threadStates.Range(func(_, v any) bool {
		if s := v.(threadState); s.whale == whaleID {
			if i := slices.Index(pressing, s.State); i >= 0 {
				best = min(best, i)
			}
		}
		return true
	})
	if best == len(pressing) {
		return ""
	}
	return pressing[best]
}

// markTurn remembers where in the session of the chat a turn ended, and what had
// been said by then. A thread begins from there. With something said that the
// whale has not read the two do not agree, and the turn is passed over.
func (c *conversation) markTurn(mark int64) {
	if mark == 0 || len(c.unread) > 0 || slices.ContainsFunc(c.outbox, func(o outgoing) bool { return o.message != 0 }) {
		return
	}
	ctx := c.e.ctx
	last, err := c.e.whales.Before(ctx, c.whale, 0, 0, 1)
	if err != nil || len(last) == 0 {
		c.check(err)
		return
	}
	p, _, err := c.e.store.progress(ctx, c.who())
	if err != nil {
		c.check(err)
		return
	}
	c.check(c.e.store.addMark(ctx, c.whale, c.session.ID, turnMark{upto: last[0].ID, mark: mark, told: p.told}))
}

// base finds the place in the session of the chat that a thread can begin from.
// It holds nothing said after the message the thread is under.
func (c *conversation) base(persona string) (session string, at turnMark, ok bool) {
	ctx := c.e.ctx
	seg, open, err := c.e.whales.CurrentSegment(ctx, c.whale)
	if err != nil || !open {
		c.check(err)
		return "", at, false
	}
	// Another persona or other tools make another session.
	print, _, err := c.e.store.session(ctx, seg.ID)
	if err != nil || print != c.e.fingerprint(persona) {
		c.check(err)
		return "", at, false
	}
	at, ok, err = c.e.store.markFor(ctx, seg.ID, c.thread)
	c.check(err)
	return seg.SessionID, at, ok
}

// openThreadSession opens the session of a thread: from the chat as it was, or
// else a new one, which is told what was said.
func (c *conversation) openThreadSession(p pass, dir string) {
	h := c.e.cfg.Harness
	parent, at, forks := c.base(p.preset.Persona)
	var id string
	c.harness(c.e.cfg.SendTimeout, func(ctx context.Context) (err error) {
		if forks {
			id, err = h.Fork(ctx, parent, at.mark, p.preset.Name, dir)
			if err == nil || errors.Is(err, ErrGone) {
				return err
			}
			c.e.log(fmt.Errorf("engine: thread %d: fork: %w", c.thread, err))
			forks = false
		}
		id, err = h.NewSession(ctx, p.preset.Name, dir)
		return err
	}, func(err error) {
		switch {
		case err == nil:
		case errors.Is(err, ErrGone):
			c.gone()
			return
		default:
			c.notOpened(fmt.Errorf("new session: %w", err))
			return
		}
		ctx := c.e.ctx
		persona := c.e.fingerprint(p.preset.Persona)
		seg, err := c.e.whales.OpenThreadSegment(ctx, c.thread, id, 0)
		if err == nil {
			err = c.e.store.addSession(ctx, seg.ID, c.whale, persona)
		}
		if err == nil && forks {
			err = c.e.store.setTold(ctx, c.who(), at.told)
		}
		if err != nil {
			c.broken(err)
			return
		}
		c.session, c.from = &session{Segment: seg, persona: persona, renewed: true}, 0
		if forks {
			c.from = at.upto
		}
		c.attached = p.gen
		// What the chat has read from outside is in it as well.
		c.register(id, forks)
	})
}

// threadNote is what a thread is told when its session begins, or has lost what
// it knew.
func (c *conversation) threadNote(ctx context.Context, n *Note) error {
	root, err := c.e.Message(ctx, c.thread)
	if err != nil {
		return err
	}
	n.Thread = &ThreadNote{Root: Said{MessageID: root.ID, FromUser: root.Kind == whale.KindUser, At: root.At, Text: rootText(root)}, Forked: c.from != 0}
	if c.from == 0 {
		text, at, err := c.e.whales.LastHandoff(ctx, c.whale)
		if err != nil {
			return err
		}
		if !at.After(root.At) { // else it knows what was said later
			n.Handoff, n.HandoffAt = text, at
		}
	}
	recent, err := c.e.whales.ThreadVerbatim(ctx, c.thread, c.from, c.e.cfg.RecentChars)
	if err != nil {
		return err
	}
	for _, m := range recent {
		s := saidOf(m)
		s.Aside = m.ThreadID != 0
		n.Recent = append(n.Recent, s)
	}
	return nil
}

func saidOf(m whale.Message) Said {
	return Said{MessageID: m.ID, FromUser: m.Kind == whale.KindUser, At: m.CreatedAt, Text: m.Body}
}

// rootText is a message for somebody who may not have it in front of them.
func rootText(m Message) string {
	var files []string
	for _, a := range m.Attachments {
		files = append(files, a.Path)
	}
	for _, f := range m.Files {
		files = append(files, f.Path)
	}
	text := cut(m.Text, rootChars)
	if len(files) > 0 {
		text = strings.TrimSpace(text + "\n(files: " + strings.Join(files, ", ") + ")")
	}
	return text
}

// rootChars is how much of the message a thread is under is quoted to it.
const rootChars = 4000

// letGo has dsh close the session of a thread nobody has used for a while. The
// next message takes it up again.
func (c *conversation) letGo() {
	if c.thread == 0 || c.idle != nil || c.session == nil || c.attached == 0 {
		return
	}
	c.idle = c.e.cfg.Clock.AfterFunc(c.e.cfg.ThreadIdle, func() {
		c.post(func() {
			c.idle = nil
			if c.atRest() && c.calling == nil && !c.compacting && c.stopping == nil && len(c.outbox) == 0 && len(c.unread) == 0 && len(c.jobs) == 0 && c.waking == nil {
				c.closeSession()
				c.attached = 0
			}
		})
	})
}

func (c *conversation) notIdle() {
	if c.idle != nil {
		c.idle()
		c.idle = nil
	}
}

// dismissThread is dismiss for a thread of a deleted whale.
func (c *conversation) dismissThread() {
	e := c.e
	e.mu.Lock()
	delete(e.threads, c.thread)
	e.mu.Unlock()
	c.closeSession()
	e.threadStates.Delete(c.thread)
	e.chatsAt.Delete(c.who())
	for id := range c.asks {
		e.cards.Delete(id)
	}
	c.notIdle()
	c.ageTimer()
	c.noToolsTimer()
	c.abandon()
	e.keeper.leave(c.who())
}

// aside is what threads refuse: what is begun there would report to the chat,
// which does not know what it was about.
func (l live) aside(what string) error {
	if l.thread == 0 {
		return nil
	}
	return refuse("This is a thread under a message. %s in the main chat only. Say so, and what the user could write there.", what)
}

// reconcileThreads tells the user which threads the last run was cut off in.
func (e *Engine) reconcileThreads(ctx context.Context, stopped map[int64]int64, lapsed []approval.Request) error {
	asks := map[int64][]int64{}
	for _, r := range lapsed {
		if r.ThreadID != 0 {
			asks[r.ThreadID] = append(asks[r.ThreadID], r.ID)
		}
	}
	for _, main := range e.pod() {
		all, err := e.whales.Threads(ctx, main.whale)
		if err != nil {
			return err
		}
		for _, t := range all {
			cut := stopped[t.RootID]
			if cut == 0 {
				// Killed before the first word of an answer.
				last, err := e.whales.Before(ctx, t.WhaleID, t.RootID, 0, 1)
				if err != nil {
					return err
				}
				if len(last) == 1 && last[0].Kind == whale.KindUser && last[0].State == whale.StateSent {
					cut = last[0].ID
				}
			}
			ids := asks[t.RootID]
			if cut == 0 && len(ids) == 0 {
				continue
			}
			c, err := e.openThread(ctx, t.WhaleID, t.RootID)
			if err != nil {
				return err
			}
			if cut != 0 {
				c.notice(Notice{Kind: NoticeCutOff}, fmt.Sprintf("cut-off-%d", cut))
				c.cutShort = true
			}
			if len(ids) > 0 {
				c.notice(Notice{Kind: NoticeLapsed, Asks: ids}, fmt.Sprintf("lapsed-%d", ids[len(ids)-1]))
			}
			c.showMemories()
			c.publish()
		}
	}
	return nil
}

// lookout is how much of what was said a call to one of our tools may look up. The
// words of a thread stay in it, so a call that cannot be placed gets nothing.
func (e *Engine) lookout(ctx context.Context, c tools.Caller, tool string) (whale.View, error) {
	if !e.sessions.hasThread(c.WhaleID) {
		return whale.View{}, nil
	}
	at, err := e.locate(ctx, c, tool)
	return whale.View{ThreadID: at.thread}, err
}
