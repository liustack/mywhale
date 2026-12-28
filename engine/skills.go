package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/skill"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

type (
	// Skill is a way of doing something the user keeps, whole.
	Skill = skill.Skill
	// SkillItem is one in a list, without its text.
	SkillItem    = skill.Item
	SkillContent = skill.Content
	SkillFile    = skill.File
	// NewSkill is what a skill is created with.
	NewSkill = skill.New
	// SkillDraft is a skill in the making, which no whale has.
	SkillDraft = skill.Draft
)

// SkillState is how a whale stands to a skill.
type SkillState string

const (
	SkillOff SkillState = "off"
	// SkillWaiting: it is on, and dsh has not said yet that the whale has it.
	// Without a session of the whale there is nobody to ask, so this can last
	// until its next message.
	SkillWaiting SkillState = "waiting"
	SkillInForce SkillState = "in_force" // dsh offers it to the whale
	SkillFailed  SkillState = "failed"   // it is on and the whale does not have it, see Cause
)

// SkillCause is why a skill that is on does not reach a whale.
type SkillCause string

const (
	SkillNotWritten SkillCause = "not_written" // to disk, Detail says why
	SkillTampered   SkillCause = "tampered"    // its files are not what we wrote
	// SkillNotTaken: the files are right and dsh leaves it out all the same. It
	// does not say why.
	SkillNotTaken SkillCause = "not_taken"
)

// SkillUse is one skill as one whale has it.
type SkillUse struct {
	SkillID int64
	WhaleID int64
	State   SkillState
	Own     bool       // it has a switch of its own, else it goes with everyone
	Cause   SkillCause // for SkillFailed
	Detail  string
}

// AskSkill is a drafted skill in Ask.Tool. Ask.Args holds a SkillProposal.
const AskSkill = "skill_draft"

// SkillProposal is what the card of a drafted skill is about.
type SkillProposal struct {
	DraftID     int64             `json:"draft_id"`
	Improves    int64             `json:"improves,omitempty"` // the skill it is a new text for
	Title       string            `json:"title"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Body        string            `json:"body"`
	Files       []tools.SkillFile `json:"files,omitempty"`
}

// maxDrafts is how many drafts can wait for the user at a time.
const maxDrafts = 3

// ErrDraftState refuses what the state of a draft does not allow.
var ErrDraftState = skill.ErrDraftState

// shelf is what is known of the folder of skills of a whale.
type shelf struct {
	round   int             // counts the times it was put in order
	want    []string        // names in the folder
	taken   map[string]bool // dsh has said that it offers them, since they were written
	missed  map[string]bool // it was asked for long enough and does not
	failed  string          // why the folder is not as it should be
	unknown []string
}

func (e *Engine) skillDir(whaleID int64) string {
	return filepath.Join(e.cfg.Dir, "skills", fmt.Sprint(whaleID))
}

// placeSkills makes the folder of a whale hold what it has switched on. dsh
// watches the folder, so nothing is started again. What goes wrong stays with
// this whale, and is told by Health and SkillUse.
func (e *Engine) placeSkills(ctx context.Context, whaleID int64) {
	e.placing.Lock()
	defer e.placing.Unlock()
	dir := e.skillDir(whaleID)
	var plan skill.Plan
	all, err := e.skills.ForWhale(ctx, whaleID)
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err == nil {
		plan, err = skill.Sync(dir, all)
	}
	var want []string
	for _, k := range all {
		want = append(want, k.Name)
	}
	e.shelfMu.Lock()
	s := e.shelves[whaleID]
	if s == nil {
		s = &shelf{taken: map[string]bool{}}
		e.shelves[whaleID] = s
	}
	s.round++
	s.want, s.missed, s.failed, s.unknown = want, nil, "", plan.Unknown
	for name := range s.taken {
		if !slices.Contains(want, name) || slices.Contains(plan.Write, name) {
			delete(s.taken, name)
		}
	}
	if err != nil {
		s.failed = err.Error()
	}
	e.shelfMu.Unlock()
	if err != nil {
		e.log(fmt.Errorf("engine: skills of whale %d: %w", whaleID, err))
	}
	e.reportSkills(whaleID)
	e.confirmSkills(whaleID)
}

// reportSkills says in Health which skills a whale should have and has not.
func (e *Engine) reportSkills(whaleID int64) {
	e.shelfMu.Lock()
	var names []string
	if s := e.shelves[whaleID]; s != nil {
		for _, name := range s.want {
			if s.missed[name] || s.failed != "" && !s.taken[name] {
				names = append(names, name)
			}
		}
		if s.failed != "" && len(names) == 0 {
			names = append(names, s.failed)
		}
	}
	e.shelfMu.Unlock()
	if len(names) > 0 {
		e.health.report(SkillMissing, whaleID, strings.Join(names, ", "))
	} else {
		e.health.clear(whaleID, SkillMissing)
	}
}

const (
	// skillLag is how long dsh gets to notice a change, and how long one that it
	// answers with may be behind.
	skillLag = time.Second
	// skillTries is how often it is asked before a skill counts as not taken.
	skillTries = 10
)

// confirmSkills asks dsh whether the whale is offered what is in its folder. A
// file dsh cannot read it leaves out without a word, so nothing counts as in
// force before this.
func (e *Engine) confirmSkills(whaleID int64) {
	e.shelfMu.Lock()
	s := e.shelves[whaleID]
	if s == nil {
		e.shelfMu.Unlock()
		return
	}
	s.round++
	round := s.round
	e.shelfMu.Unlock()
	e.spawn(func() {
		for try := 1; ; try++ {
			if !e.pause(skillLag) {
				return
			}
			names, err := e.offered(whaleID)
			if errors.Is(err, ErrNoSession) || errors.Is(err, ErrGone) {
				return // it is asked again once there is a session
			}
			if err != nil {
				e.log(fmt.Errorf("engine: skills of whale %d: %w", whaleID, err))
				return
			}
			e.shelfMu.Lock()
			if s.round != round {
				e.shelfMu.Unlock()
				return // somebody else is asking for a newer state
			}
			missed := map[string]bool{}
			for _, name := range s.want {
				if slices.Contains(names, name) {
					s.taken[name] = true
				} else {
					delete(s.taken, name)
					missed[name] = true
				}
			}
			over := len(missed) == 0 || try == skillTries
			if over {
				s.missed = missed
			}
			e.shelfMu.Unlock()
			if over {
				e.reportSkills(whaleID)
				e.events.emit(Event{Kind: SkillsChanged, WhaleID: whaleID})
				return
			}
		}
	})
}

// pause waits, and reports false when the engine closes first.
func (e *Engine) pause(d time.Duration) bool {
	done := make(chan struct{})
	stop := e.cfg.Clock.AfterFunc(d, func() { close(done) })
	select {
	case <-done:
		return true
	case <-e.ctx.Done():
	case <-e.stopReading:
	}
	stop()
	return false
}

// offered asks dsh for the skills of a whale, in any session of it that is
// open.
func (e *Engine) offered(whaleID int64) ([]string, error) {
	for _, id := range e.sessions.of(whaleID) {
		ctx, cancel := e.timeout(e.cfg.SendTimeout)
		names, err := e.cfg.Harness.Skills(ctx, id)
		cancel()
		if !errors.Is(err, ErrNoSession) {
			return names, err
		}
	}
	return nil, ErrNoSession
}

// skillsChanged puts every folder in order after a change of the library.
func (e *Engine) skillsChanged() {
	e.events.emit(Event{Kind: SkillsChanged})
	for _, c := range e.pod() {
		e.placeSkills(e.ctx, c.whale)
	}
}

// Skills lists the library by name.
func (e *Engine) Skills(ctx context.Context) ([]SkillItem, error) { return e.skills.List(ctx) }

// SearchSkills finds skills by what is in them, the closest first.
func (e *Engine) SearchSkills(ctx context.Context, text string) ([]SkillItem, error) {
	return e.skills.Search(ctx, text)
}

// Skill gives one with its text and files.
func (e *Engine) Skill(ctx context.Context, id int64) (Skill, error) { return e.skills.Skill(ctx, id) }

// changeSkills does something to the library and brings the whales up to it.
func (e *Engine) changeSkills(f func() error) error {
	if !e.isOpen() {
		return ErrClosed
	}
	if err := f(); err != nil {
		return err
	}
	e.skillsChanged()
	return nil
}

// CreateSkill adds a skill the user wrote. The error of a text that cannot be
// one names everything that is wrong with it.
func (e *Engine) CreateSkill(ctx context.Context, n NewSkill) (k Skill, err error) {
	return k, e.changeSkills(func() error {
		k, err = e.skills.Create(ctx, n)
		return err
	})
}

// UpdateSkill replaces what a skill says. Whales have the new text from their
// next turn on.
func (e *Engine) UpdateSkill(ctx context.Context, id int64, c SkillContent) (k Skill, err error) {
	return k, e.changeSkills(func() error {
		k, err = e.skills.Update(ctx, id, c)
		return err
	})
}

// DeleteSkill removes a skill, from every whale too.
func (e *Engine) DeleteSkill(ctx context.Context, id int64) error {
	return e.changeSkills(func() error { return e.skills.Delete(ctx, id) })
}

// SetSkillForEveryone switches a skill for all whales without a switch of
// their own, those yet to come too.
func (e *Engine) SetSkillForEveryone(ctx context.Context, id int64, on bool) error {
	return e.changeSkills(func() error { return e.skills.SetEveryone(ctx, id, on) })
}

// SetSkillForWhale switches a skill for one whale, whatever everyone has.
func (e *Engine) SetSkillForWhale(ctx context.Context, id, whaleID int64, on bool) error {
	return e.changeSkills(func() error { return e.skills.SetWhale(ctx, id, whaleID, on) })
}

// SkillFollowsEveryone takes away the switch a whale has of its own for a skill.
func (e *Engine) SkillFollowsEveryone(ctx context.Context, id, whaleID int64) error {
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return err
	}
	return e.changeSkills(func() error { return e.skills.ClearWhale(ctx, id, whaleID) })
}

// WhaleSkills are all skills as one whale has them.
type WhaleSkills struct {
	Uses []SkillUse // by the name of the skill
	// Unknown are folders somebody else put next to the skills of the whale. dsh
	// reads them too, and the app leaves them alone.
	Unknown []string
	Dir     string // where they are
}

// WhaleSkills says how a whale stands to each skill.
func (e *Engine) WhaleSkills(ctx context.Context, whaleID int64) (WhaleSkills, error) {
	out := WhaleSkills{Dir: e.skillDir(whaleID)}
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return out, err
	}
	all, err := e.skills.List(ctx)
	if err != nil {
		return out, err
	}
	state, err := e.shelfState(ctx, whaleID)
	if err != nil {
		return out, err
	}
	for _, k := range all {
		out.Uses = append(out.Uses, state(k))
	}
	e.shelfMu.Lock()
	defer e.shelfMu.Unlock()
	if s := e.shelves[whaleID]; s != nil {
		out.Unknown = slices.Clone(s.unknown)
	}
	return out, nil
}

// SkillUses says how every whale stands to one skill, in the order of the
// whales.
func (e *Engine) SkillUses(ctx context.Context, id int64) ([]SkillUse, error) {
	all, err := e.skills.List(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(k SkillItem) bool { return k.ID == id })
	if i < 0 {
		return nil, skill.ErrNotFound
	}
	whales, err := e.whales.Whales(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []SkillUse
	for _, w := range whales {
		state, err := e.shelfState(ctx, w.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, state(all[i]))
	}
	return out, nil
}

// shelfState compares what a whale should have with what is on disk now and
// with what dsh said.
func (e *Engine) shelfState(ctx context.Context, whaleID int64) (func(SkillItem) SkillUse, error) {
	e.placing.Lock()
	defer e.placing.Unlock()
	on, err := e.skills.ForWhale(ctx, whaleID)
	if err != nil {
		return nil, err
	}
	own, err := e.skills.OwnSwitches(ctx, whaleID)
	if err != nil {
		return nil, err
	}
	disk, diskErr := skill.Compare(e.skillDir(whaleID), on)
	e.shelfMu.Lock()
	defer e.shelfMu.Unlock()
	s := shelf{}
	if known := e.shelves[whaleID]; known != nil {
		s = *known
		s.taken, s.missed = copied(known.taken), copied(known.missed)
	}
	return func(k SkillItem) SkillUse {
		u := SkillUse{SkillID: k.ID, WhaleID: whaleID, State: SkillWaiting}
		_, u.Own = own[k.ID]
		fail := func(why SkillCause, detail string) { u.State, u.Cause, u.Detail = SkillFailed, why, detail }
		switch {
		case !slices.ContainsFunc(on, func(x Skill) bool { return x.ID == k.ID }):
			u.State = SkillOff
		case diskErr != nil:
			fail(SkillNotWritten, diskErr.Error())
		case slices.Contains(disk.Write, k.Name) && s.failed != "":
			fail(SkillNotWritten, s.failed)
		case slices.Contains(disk.Write, k.Name) && slices.Contains(s.want, k.Name):
			fail(SkillTampered, "")
		case s.missed[k.Name]:
			fail(SkillNotTaken, "")
		case s.taken[k.Name]:
			u.State = SkillInForce
		}
		return u
	}, nil
}

func copied(m map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// SkillAsk is a stretch of a conversation the user wants kept as a skill.
type SkillAsk struct {
	// From and To are the first and the last message of it. To can be left 0,
	// for From alone.
	From, To int64
	Hint     string // in the user's words, may be empty
	Improves int64  // a skill to be made better by it, 0 for a new one
}

// AskForSkill has the whale write a skill from a stretch of its chat.
// The draft comes as a card, and is in effect only once the user agrees. It
// can be watched in SkillDrafts, also when it comes to nothing.
func (e *Engine) AskForSkill(ctx context.Context, whaleID int64, a SkillAsk) (SkillDraft, error) {
	if a.To == 0 {
		a.To = a.From
	}
	first, err := e.whales.Message(ctx, a.From)
	if err != nil {
		return SkillDraft{}, err
	}
	last, err := e.whales.Message(ctx, a.To)
	if err != nil {
		return SkillDraft{}, err
	}
	if first.WhaleID != whaleID || last.WhaleID != whaleID || first.CardID != 0 || last.CardID != 0 {
		return SkillDraft{}, skill.ErrSource
	}
	c, err := e.conversation(whaleID)
	if err != nil {
		return SkillDraft{}, err
	}
	var d SkillDraft
	err = c.call(ctx, func() error {
		var err error
		d, err = e.skills.StartDraft(e.ctx, skill.NewDraft{
			Source: skill.Source{WhaleID: whaleID, FromID: a.From, ToID: a.To}, Hint: a.Hint, SkillID: a.Improves,
		})
		if err != nil {
			return err
		}
		c.outbox = append(c.outbox, outgoing{request: fmt.Sprintf("skill-%d", d.ID), text: SkillAskText(d), draft: d.ID})
		c.post(c.next)
		return nil
	})
	if err == nil {
		e.events.emit(Event{Kind: SkillsChanged})
	}
	return d, err
}

// TeachSkill says to the main whale what the user wrote in the window of the
// skills, in their words, to have it kept as a skill. key is as in Outgoing.
// The whale can ask back, and what it writes takes the user's yes on its card as
// any draft does.
func (e *Engine) TeachSkill(ctx context.Context, key, text string) (Message, error) {
	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return Message{}, err
	}
	i := slices.IndexFunc(all, func(w whale.Whale) bool { return w.Primary })
	if i < 0 {
		return Message{}, whale.ErrWhaleNotFound
	}
	return e.Send(ctx, all[i].ID, Outgoing{Key: key, Text: text, teaches: true})
}

// draftOver is for a turn that was to write a draft and has ended, or was never
// begun. One that is still being written comes to nothing.
func (e *Engine) draftOver(id int64, why string) {
	d, err := e.skills.Draft(e.ctx, id)
	if errors.Is(err, skill.ErrNotFound) {
		return
	}
	if err == nil && d.State == skill.DraftWriting {
		err = e.skills.FailDraft(e.ctx, id, why)
		e.events.emit(Event{Kind: SkillsChanged})
	}
	if err != nil {
		e.log(fmt.Errorf("engine: draft %d: %w", id, err))
	}
}

// Why a draft came to nothing. The interface puts them in the user's words.
const (
	DraftInterrupted = skill.Interrupted
	DraftNotSent     = "not sent"
	DraftNotWritten  = "not written"
)

// SkillDrafts lists the drafts, the newest first. One that waits for the user
// has a card in the conversation too.
func (e *Engine) SkillDrafts(ctx context.Context) ([]SkillDraft, error) { return e.skills.Drafts(ctx) }

// AcceptSkill makes a draft a skill, with the text as the user left it. Like
// one the user wrote, a new one goes to every whale from its next turn on, as
// each reads when to use it. One improved keeps who has it.
func (e *Engine) AcceptSkill(ctx context.Context, draftID int64, c SkillContent) (k Skill, err error) {
	d, err := e.skills.Draft(ctx, draftID)
	if err != nil {
		return k, err
	}
	err = e.onDraft(ctx, d, func(at *conversation, r *approval.Request) error {
		k, err = at.acceptDraft(r, d, c)
		return err
	})
	return k, err
}

// DropSkillDraft forgets a draft. One that waits for the user is refused by
// that.
func (e *Engine) DropSkillDraft(ctx context.Context, draftID int64) error {
	d, err := e.skills.Draft(ctx, draftID)
	if err != nil {
		return err
	}
	return e.onDraft(ctx, d, func(at *conversation, r *approval.Request) error {
		if r != nil {
			return at.turnDown(*r)
		}
		err := e.skills.DropDraft(e.ctx, draftID)
		e.events.emit(Event{Kind: SkillsChanged})
		return err
	})
}

// onDraft runs f in the chat a draft is from, with the card that asks
// about it, nil for none.
func (e *Engine) onDraft(ctx context.Context, d SkillDraft, f func(*conversation, *approval.Request) error) error {
	c, err := e.conversation(d.Source.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		r, err := e.draftCard(e.ctx, d.ID)
		if err != nil {
			return err
		}
		return f(c, r)
	})
}

// draftCard finds the pending request about a draft.
func (e *Engine) draftCard(ctx context.Context, draftID int64) (*approval.Request, error) {
	all, err := e.approvals.Pending(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range all {
		if p, ok := proposedSkill(r); ok && p.DraftID == draftID {
			return &r, nil
		}
	}
	return nil, nil
}

func proposedSkill(r approval.Request) (p SkillProposal, ok bool) {
	ok = r.Standing && r.Tool == AskSkill && json.Unmarshal(r.Detail, &p) == nil
	return p, ok
}

func (p SkillProposal) content() SkillContent {
	c := SkillContent{Name: p.Name, Title: p.Title, Description: p.Description, Body: p.Body}
	for _, f := range p.Files {
		c.Files = append(c.Files, SkillFile{Path: f.Path, Content: []byte(f.Text)})
	}
	return c
}

// acceptDraft makes a draft a skill of all whales, and settles the card about
// it.
func (c *conversation) acceptDraft(r *approval.Request, d SkillDraft, text SkillContent) (Skill, error) {
	e := c.e
	k, err := e.skills.AcceptDraft(e.ctx, d.ID, text, true)
	if err != nil {
		return k, err
	}
	// The user agreed to give it to this whale. A new one is for all already,
	// an improved one that is not for all gets a switch for it.
	if !k.Everyone {
		if err := e.skills.SetWhale(e.ctx, k.ID, c.whale, true); err != nil {
			return k, err
		}
	}
	if r != nil {
		if _, err := e.approvals.Allow(e.ctx, r.ID); err != nil {
			return k, err
		}
		c.closeRequest(r.ID)
		c.tellAsker(*r, SkillMadeText(k), false)
	}
	e.skillsChanged()
	return k, nil
}

// reconcileSkills puts the drafts and their cards in order after the last run,
// and the folders of all whales.
func (e *Engine) reconcileSkills(ctx context.Context) error {
	if _, err := e.skills.Reconcile(ctx); err != nil {
		return err
	}
	all, err := e.approvals.Pending(ctx)
	if err != nil {
		return err
	}
	for _, r := range all {
		p, ok := proposedSkill(r)
		if !ok {
			continue
		}
		// The application went away in between: the draft is a skill already, or
		// nothing.
		if _, err := e.skills.Draft(ctx, p.DraftID); errors.Is(err, skill.ErrNotFound) {
			if _, err := e.approvals.Cancel(ctx, r.ID); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	for _, c := range e.pod() {
		e.placeSkills(ctx, c.whale)
	}
	return nil
}

func (b backend) ListSkills(ctx context.Context, c tools.Caller) ([]tools.Skill, error) {
	all, err := b.e.skills.ForWhale(ctx, c.WhaleID)
	if err != nil {
		return nil, err
	}
	state, err := b.e.shelfState(ctx, c.WhaleID)
	if err != nil {
		return nil, err
	}
	out := make([]tools.Skill, len(all))
	for i, k := range all {
		out[i] = tools.Skill{ID: k.ID, Name: k.Name, Title: k.Title, Description: k.Description,
			InForce: state(SkillItem{ID: k.ID, Name: k.Name}).State != SkillFailed}
	}
	return out, nil
}

func (b backend) DraftSkill(ctx context.Context, c tools.Caller, t tools.SkillDraft) error {
	e := b.e
	at, err := e.locate(ctx, c, AskSkill)
	if err != nil {
		return err
	}
	if at.task != 0 {
		return refuse("This is a long task, which nobody follows. Say in your result that this could be kept as a skill, and let the user ask for it.")
	}
	p := SkillProposal{Improves: t.Improves, Title: oneLine(t.Title), Name: t.Name, Description: t.Description, Body: t.Body, Files: t.Files}
	d, mine, err := e.writeDraft(ctx, at, t, p.content())
	if err != nil {
		return err
	}
	p.DraftID, p.Improves = d.ID, d.SkillID
	var replaced []approval.Request
	err = e.request(ctx, at, AskSkill, p.Description, p, func(pending []approval.Request) error {
		for _, r := range pending {
			if had, ok := proposedSkill(r); ok && r.WhaleID == at.whale && had.Name == p.Name {
				replaced = append(replaced, r)
			}
		}
		if len(pending)-len(replaced) >= maxDrafts {
			return refuse("The user has %d drafts to look at already. Wait for what they say.", len(pending))
		}
		return nil
	})
	if err != nil {
		if mine {
			e.draftGone(d.ID)
		} else {
			e.draftOver(d.ID, DraftNotWritten)
		}
		return err
	}
	for _, r := range replaced {
		e.replaceDraft(r)
	}
	e.events.emit(Event{Kind: SkillsChanged})
	return nil
}

// writeDraft fills the draft the user asked for, or a new one. mine says that
// it is a new one.
func (e *Engine) writeDraft(ctx context.Context, at live, t tools.SkillDraft, c SkillContent) (d SkillDraft, mine bool, err error) {
	if t.DraftID != 0 {
		d, err = e.skills.Draft(ctx, t.DraftID)
		if errors.Is(err, skill.ErrNotFound) || err == nil && d.Source.WhaleID != at.whale {
			return d, false, refuse("Nobody asked you for draft #%d. Leave draft_id out.", t.DraftID)
		}
		if err != nil {
			return d, false, err
		}
		if d.State != skill.DraftWriting {
			return d, false, refuse("Draft #%d is written already. Leave draft_id out to give the user another one.", t.DraftID)
		}
	}
	if t.Improves != 0 {
		if _, err := e.skills.Skill(ctx, t.Improves); errors.Is(err, skill.ErrNotFound) {
			return d, false, refuse("There is no skill #%d. Take the number from skill_list.", t.Improves)
		} else if err != nil {
			return d, false, err
		}
	}
	if t.DraftID == 0 {
		from := at.message
		last, err := e.whales.Before(ctx, at.whale, 0, 0, 1)
		if err != nil {
			return d, false, err
		}
		if len(last) == 0 {
			return d, false, refuse("Nothing was said yet that a skill could come from.")
		}
		if from == 0 || from > last[0].ID {
			from = last[0].ID
		}
		d, err = e.skills.StartDraft(ctx, skill.NewDraft{
			Source: skill.Source{WhaleID: at.whale, FromID: from, ToID: last[0].ID}, SkillID: t.Improves,
		})
		mine = true
		if err != nil {
			return d, false, err
		}
	}
	filled, err := e.skills.FillDraft(ctx, d.ID, c, t.Improves)
	if err == nil {
		return filled, mine, nil
	}
	if mine {
		e.draftGone(d.ID)
	}
	switch {
	case errors.Is(err, skill.ErrContent):
		return d, mine, refuse("This cannot be a skill yet, nothing was shown to the user. Mend all of it and call this again. %s", strings.TrimPrefix(err.Error(), skill.ErrContent.Error()+": "))
	case errors.Is(err, skill.ErrNameTaken):
		return d, mine, refuse("There is a skill called %s already, see skill_list. Give its number in improves to change it, or take another name.", c.Name)
	}
	return d, mine, err
}

func (e *Engine) draftGone(id int64) {
	if err := e.skills.DropDraft(e.ctx, id); err != nil {
		e.log(fmt.Errorf("engine: draft %d: %w", id, err))
	}
}

// replaceDraft takes back a card that a newer draft of the same skill stands in
// for.
func (e *Engine) replaceDraft(r approval.Request) {
	c := e.of(who{whale: r.WhaleID})
	if c == nil {
		return
	}
	c.post(func() {
		if _, err := e.approvals.Cancel(e.ctx, r.ID); err != nil {
			if !errors.Is(err, approval.ErrDecided) {
				c.check(err)
			}
			return
		}
		c.closeRequest(r.ID)
		if p, ok := proposedSkill(r); ok {
			e.draftGone(p.DraftID)
		}
		c.publish()
	})
}
