package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/liustack/mywhale/skill"
)

// skillsEvery is how often the folder of installed skills is looked at for a change.
// A look reads names, sizes and times, and no file.
const skillsEvery = 5 * time.Second

// installed are the skills in Config.Skills, as they were read last. shelfMu guards
// it.
type installed struct {
	all    []skill.Installed
	stamp  string // of the folder, before it was read
	unread string // why it could not be read, empty when it could
	failed string // why the copy is not as it should be
	// strange is what somebody else put in the copy.
	strange []string
}

// why is why a whale does not have one of them, empty when it should.
func (s *installed) why(k skill.Installed) (SkillCause, string) {
	if k.Problem == "" && s.failed != "" {
		return SkillNotWritten, s.failed
	}
	return SkillCause(k.Problem), k.Detail
}

// InstalledSkill is a skill installed on this computer, in the folder all agents
// share. Every whale has it, and the application never changes it.
type InstalledSkill struct {
	skill.Installed
	Path string // of its folder
	// Cause is why it does not reach the whales, empty when it does.
	Cause SkillCause
	Why   string // more about that, in the words of the system
	// Missed are the whales dsh does not offer it to. Waiting are those nobody could
	// ask about yet, see SkillWaiting.
	Missed, Waiting []int64
}

// installedDir holds the copy the whales read, one for all of them.
func (e *Engine) installedDir() string { return filepath.Join(e.cfg.Dir, "skills", "installed") }

// takeInstalled reads the folder of installed skills and brings the copy up to it.
// When the folder cannot be read, the whales keep what they have.
func (e *Engine) takeInstalled(ctx context.Context) {
	if e.cfg.Skills == "" {
		return
	}
	e.placing.Lock()
	defer e.placing.Unlock()
	stamp := skill.StampInstalled(e.cfg.Skills) // first, so that a change meanwhile shows next time
	all, err := skill.ReadInstalled(e.cfg.Skills)
	if err != nil {
		e.log(fmt.Errorf("engine: installed skills: %w", err))
		e.shelfMu.Lock()
		defer e.shelfMu.Unlock()
		e.installed.stamp, e.installed.unread = stamp, err.Error()
		return
	}
	now := installed{stamp: stamp}
	kept, err := e.skills.List(ctx)
	var plan skill.Plan
	if err == nil {
		var names []string
		for _, k := range kept {
			names = append(names, k.Name)
		}
		skill.NameClashes(all, names)
		plan, err = skill.PlaceInstalled(e.installedDir(), all)
	}
	if err != nil {
		e.log(fmt.Errorf("engine: copy the installed skills: %w", err))
		now.failed = err.Error()
	}
	now.all, now.strange = all, plan.Unknown
	e.shelfMu.Lock()
	defer e.shelfMu.Unlock()
	e.installed = now
	for _, k := range all {
		if !slices.Contains(plan.Write, k.Folder) {
			continue
		}
		for _, s := range e.shelves {
			delete(s.taken, k.Name) // dsh has yet to say that it has the new one
		}
	}
}

// tendInstalled brings the whales up to what is installed for as long as the engine
// runs.
func (e *Engine) tendInstalled() {
	if e.cfg.Skills == "" {
		return
	}
	for e.pause(skillsEvery) {
		e.shelfMu.Lock()
		was := e.installed.stamp
		e.shelfMu.Unlock()
		if skill.StampInstalled(e.cfg.Skills) != was {
			e.skillsChanged()
		}
	}
}

// InstalledSkills lists what is installed on this computer, by name of folder, with
// whether the whales have it.
func (e *Engine) InstalledSkills() []InstalledSkill {
	pod := e.pod()
	e.shelfMu.Lock()
	defer e.shelfMu.Unlock()
	out := make([]InstalledSkill, len(e.installed.all))
	for i, k := range e.installed.all {
		x := InstalledSkill{Installed: k, Path: filepath.Join(e.cfg.Skills, k.Folder)}
		x.Cause, x.Why = e.installed.why(k)
		for _, c := range pod {
			switch s := e.shelves[c.whale]; {
			case x.Cause != "":
			case s == nil:
				x.Waiting = append(x.Waiting, c.whale)
			case s.missed[k.Name]:
				x.Missed = append(x.Missed, c.whale)
			case !s.taken[k.Name]:
				x.Waiting = append(x.Waiting, c.whale)
			}
		}
		if len(x.Missed) > 0 {
			x.Cause = SkillNotTaken
		}
		out[i] = x
	}
	return out
}

// SkillsFolder is where the installed skills lie. unread is why it cannot be read,
// empty when it can. InstalledSkills then gives what it held before.
func (e *Engine) SkillsFolder() (path, unread string) {
	e.shelfMu.Lock()
	defer e.shelfMu.Unlock()
	return e.cfg.Skills, e.installed.unread
}

// gesture is how a user calls a skill by its name anywhere in a message. dsh puts
// the skill in front of the whale then, see SKILL_GESTURE in dsh-tool-skill.
var gesture = regexp.MustCompile(`(?:^|\s)/([a-z0-9]+(?:-[a-z0-9]+)*)`)

// calls says whether a message puts an installed skill in front of the whale. What
// it says is from outside, whoever called it.
func (e *Engine) calls(text string) bool {
	e.shelfMu.Lock()
	defer e.shelfMu.Unlock()
	for _, m := range gesture.FindAllStringSubmatch(text, -1) {
		if slices.ContainsFunc(e.installed.all, func(k skill.Installed) bool { return k.Problem == "" && k.Name == m[1] }) {
			return true
		}
	}
	return false
}
