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
	// SkillSource is the stretch of a chat a skill was made from.
	SkillSource = skill.Source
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

	// Those only an InstalledSkill has, see skill.Problem.
	SkillNoText     = SkillCause(skill.NoText)
	SkillLostLink   = SkillCause(skill.LostLink)
	SkillBadHead    = SkillCause(skill.BadHead)
	SkillSameName   = SkillCause(skill.SameName)
	SkillTooBig     = SkillCause(skill.TooBig)
	SkillUnreadable = SkillCause(skill.Unreadable)
	SkillNoRoom     = SkillCause(skill.NoRoom)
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

// AskSkill is a drafted skill in Ask.Tool. Ask.Args holds a SkillProposal. None
// come any more, and those from before wait for the user as they did.
const AskSkill = "skill_draft"

// SkillProposal is what the card of a drafted skill is about.
type SkillProposal struct {
	DraftID     int64          `json:"draft_id"`
	Improves    int64          `json:"improves,omitempty"` // the skill it is a new text for
	Title       string         `json:"title"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Body        string         `json:"body"`
	Files       []ProposedFile `json:"files,omitempty"`
}

// ProposedFile goes with a drafted skill.
type ProposedFile struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// ErrDraftState refuses what the state of a draft does not allow.
var ErrDraftState = skill.ErrDraftState

// shelf is what is known of the folder of skills of a whale.
type shelf struct {
	round   int             // counts the times it was put in order
	want    []string        // names in the folder, and of the installed ones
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
	for _, k := range e.installed.all {
		if k.Problem == "" {
			want = append(want, k.Name)
		}
	}
	s := e.shelves[whaleID]
	if s == nil {
		s = &shelf{taken: map[string]bool{}}
		e.shelves[whaleID] = s
	}
	s.round++
	s.want, s.missed, s.failed, s.unknown = want, nil, e.installed.failed, slices.Concat(plan.Unknown, e.installed.strange)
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

// skillsChanged puts every folder in order after a change of the library, or of
// what is installed on this computer.
func (e *Engine) skillsChanged() {
	e.takeInstalled(e.ctx)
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

// Why a draft came to nothing. The interface puts them in the user's words. No
// whale drafts a skill any more: how it does a job for its user is a memory, see
// WayOffer. The drafts there are stay until the user has taken them or not.
const (
	DraftInterrupted = skill.Interrupted
	DraftNotSent     = "not sent"
	DraftNotWritten  = "not written"
)

// SkillDrafts lists the drafts, the newest first. One that waits for the user
// has a card in the conversation too.
func (e *Engine) SkillDrafts(ctx context.Context) ([]SkillDraft, error) { return e.skills.Drafts(ctx) }

// DropSkillDraft forgets a draft. One that waits for the user is refused by
// that.
func (e *Engine) DropSkillDraft(ctx context.Context, draftID int64) error {
	d, err := e.skills.Draft(ctx, draftID)
	if err != nil {
		return err
	}
	c, err := e.conversation(d.Source.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		r, err := e.draftCard(e.ctx, d.ID)
		if err != nil {
			return err
		}
		if r != nil {
			return c.turnDown(*r)
		}
		err = e.skills.DropDraft(e.ctx, draftID)
		e.events.emit(Event{Kind: SkillsChanged})
		return err
	})
}

func (e *Engine) draftGone(id int64) {
	if err := e.skills.DropDraft(e.ctx, id); err != nil {
		e.log(fmt.Errorf("engine: draft %d: %w", id, err))
	}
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

// acceptDraft makes a draft a skill of all whales, and settles the card r
// about it. Like one the user wrote, a new one goes to every whale from its next
// turn on, as each reads when to use it. One improved keeps who has it.
func (c *conversation) acceptDraft(r approval.Request, d SkillDraft, text SkillContent) error {
	e := c.e
	k, err := e.skills.AcceptDraft(e.ctx, d.ID, text, true)
	if err != nil {
		return err
	}
	// The user agreed to give it to this whale. A new one is for all already,
	// an improved one that is not for all gets a switch for it.
	if !k.Everyone {
		if err := e.skills.SetWhale(e.ctx, k.ID, c.whale, true); err != nil {
			return err
		}
	}
	if _, err := e.approvals.Allow(e.ctx, r.ID); err != nil {
		return err
	}
	c.closeRequest(r.ID)
	c.tellAsker(r, SkillMadeText(k), false)
	e.skillsChanged()
	return nil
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
	e.takeInstalled(ctx)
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
