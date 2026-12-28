package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/skill"
)

// SkillCause is why an installed skill does not reach a whale.
type SkillCause string

const (
	SkillNotWritten SkillCause = "not_written" // to the copy, InstalledSkill.Why says why
	// SkillNotTaken: the files are right and dsh leaves it out all the same. It
	// does not say why.
	SkillNotTaken SkillCause = "not_taken"

	// Those of the skill itself, see skill.Problem.
	SkillNoText     = SkillCause(skill.NoText)
	SkillLostLink   = SkillCause(skill.LostLink)
	SkillBadHead    = SkillCause(skill.BadHead)
	SkillSameName   = SkillCause(skill.SameName)
	SkillTooBig     = SkillCause(skill.TooBig)
	SkillUnreadable = SkillCause(skill.Unreadable)
	SkillNoRoom     = SkillCause(skill.NoRoom)
)

// shelf is what is known of the installed skills one whale is offered.
type shelf struct {
	round  int             // counts the times it was put in order
	want   []string        // the names of the installed ones that can be used
	taken  map[string]bool // dsh has said that it offers them, since they were written
	missed map[string]bool // it was asked for long enough and does not
	failed string          // why the copy is not as it should be
}

// placeSkills takes down what a whale should be offered now, and asks dsh about it.
// The copy is one for all whales and dsh watches it, so nothing is started again.
// What goes wrong stays with this whale, and is told by Health and InstalledSkills.
func (e *Engine) placeSkills(whaleID int64) {
	e.shelfMu.Lock()
	var want []string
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
	s.want, s.missed, s.failed = want, nil, e.installed.failed
	for name := range s.taken {
		if !slices.Contains(want, name) {
			delete(s.taken, name)
		}
	}
	e.shelfMu.Unlock()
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

// skillsChanged brings the copy and every whale up to what is installed on this
// computer, and tells the interface.
func (e *Engine) skillsChanged() {
	e.reconcileSkills()
	e.events.emit(Event{Kind: SkillsChanged})
}

// reconcileSkills brings the copy and every whale up to what is installed.
func (e *Engine) reconcileSkills() {
	e.takeInstalled()
	for _, c := range e.pod() {
		e.placeSkills(c.whale)
	}
}
