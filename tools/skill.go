package tools

import (
	"context"
	"fmt"
	"strings"
)

func (s *Server) addSkillTools() {
	add(s, Standing, "skill_list",
		"List the skills kept in this app, with their numbers. Those installed on this computer are not among them. "+
			"To use one, load it with the skill tool. Use this before skill_draft, to improve a skill that is there instead of making a second one.",
		object(props{}),
		func(ctx context.Context, c Caller, _ struct{}) (string, error) {
			found, err := s.cfg.Backend.ListSkills(ctx, c)
			if err != nil {
				return "", err
			}
			if len(found) == 0 {
				return "No skills are kept in this app. Those installed on this computer the skill tool has.", nil
			}
			lines := make([]string, len(found))
			for i, k := range found {
				note := ""
				if !k.InForce {
					note = " (cannot be loaded right now)"
				}
				lines[i] = fmt.Sprintf("#%d %s, %q%s: %s", k.ID, k.Name, oneLine(k.Title), note, oneLine(k.Description))
			}
			return strings.Join(lines, "\n"), nil
		})

	add(s, OnDemand, "skill_draft",
		"Use when the user wants to keep how you just did something, to have it done the same way next time, or when a note from the app asks for a draft.\n"+
			"It writes a skill for the user to look at. Nothing takes effect unless the user agrees on the card. "+
			"To change a draft they have not decided on yet, call this again with the same name. Not inside a long task.",
		object(props{
			"title":       str("What the user sees it as, in their language.", MaxTitle),
			"name":        str("Short name to call it by: lower case letters, digits and single hyphens, like weekly-report.", MaxSkillName),
			"description": str("What it does and when to use it. This is all you will see before you load it, so name the occasions and the words the user is likely to use.", MaxSkillDescription),
			"body": str("The skill itself, in Markdown: the steps in order, what to watch out for, how the user wants the result, how to check it. "+
				"Write it for somebody who has not seen this conversation. Leave out what only held this one time, and never put in passwords or keys.", MaxSkillBody),
			"files": list("Files that go with it, such as a template or a script. Usually none.", object(props{
				"path": str("Path below the folder of the skill, like templates/report.md.", MaxPath),
				"text": str("What is in the file.", MaxSkillFile),
			}, "path", "text"), MaxSkillFiles),
			"improves": number("Only to change a skill that is there: its number, from skill_list. Give the whole new text, not only the change."),
			"draft_id": number("Only when a note from the app asks for this draft: the number it gave you."),
		}, "title", "name", "description", "body"),
		func(ctx context.Context, c Caller, a SkillDraft) (string, error) {
			var v check
			v.text("title", &a.Title, MaxTitle, true)
			v.text("name", &a.Name, MaxSkillName, true)
			v.text("description", &a.Description, MaxSkillDescription, true)
			v.text("body", &a.Body, MaxSkillBody, true)
			if len(a.Files) > MaxSkillFiles {
				v.fail("give at most %d files.", MaxSkillFiles)
			}
			for i := range a.Files {
				v.text(fmt.Sprintf("path of file %d", i+1), &a.Files[i].Path, MaxPath, true)
				if n := len([]rune(a.Files[i].Text)); n > MaxSkillFile {
					v.fail("text of file %d is too long: %d characters, the limit is %d.", i+1, n, MaxSkillFile)
				}
			}
			v.optional("improves", a.Improves)
			v.optional("draft_id", a.DraftID)
			if v.err != nil {
				return "", v.err
			}
			if err := s.cfg.Backend.DraftSkill(ctx, c, a); err != nil {
				return "", err
			}
			return "The user sees the draft on a card. It is not in effect and you do not have it unless they agree. Tell them in a sentence what it covers, and do not repeat its text.", nil
		})
}
