package tools

import (
	"context"
	"fmt"
	"strings"
)

func (s *Server) addSkillTools() {
	add(s, Standing, "skill_list",
		"List the skills kept in this app, with their numbers. Those installed on this computer are not among them. "+
			"To use one, load it with the skill tool.",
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
}
