package tools

import (
	"context"
	"fmt"
)

func (s *Server) addDeliveryTools() {
	add(s, Standing, "present",
		"Hand finished files to the user: they appear as file cards in the chat. "+
			"Use it for results meant for the user, not for scratch or working files. Writing a path in a message does not do this.",
		object(props{
			"paths":   list("Absolute paths of the files.", map[string]any{"type": "string", "maxLength": MaxPath}, MaxFiles),
			"note":    str("One sentence in the user's language saying what these are.", MaxNote),
			"task_id": taskArg(),
		}, "paths", "note"),
		func(ctx context.Context, c Caller, a struct {
			Paths []string `json:"paths"`
			Note  string   `json:"note"`
			inTask
		}) (string, error) {
			var v check
			switch {
			case len(a.Paths) == 0:
				v.fail("paths is required.")
			case len(a.Paths) > MaxFiles:
				v.fail("give at most %d files.", MaxFiles)
			}
			for i := range a.Paths {
				v.path(fmt.Sprintf("paths %d", i+1), &a.Paths[i], true)
			}
			v.text("note", &a.Note, MaxNote, true)
			if v.err != nil {
				return "", v.err
			}
			pages, err := s.cfg.Backend.Present(ctx, c, Delivery{Paths: a.Paths, Note: a.Note})
			if err != nil {
				return "", err
			}
			return "Shown to the user as file cards." + presented(pages), nil
		})

	add(s, Standing, "folder_request",
		"Ask the user to add a folder for you, so that your long tasks may change files in it. "+
			"They decide on a card, and this returns at once. A yes adds it for you, and not for the other whales. "+
			"Ask only when the job at hand needs it, for the narrowest folder that will do.",
		object(props{
			"path":    str("Absolute path of the folder.", MaxPath),
			"reason":  str("Why you need it, one sentence in the user's language. The user reads this.", MaxReason),
			"task_id": taskArg(),
		}, "path", "reason"),
		func(ctx context.Context, c Caller, a struct {
			Path   string `json:"path"`
			Reason string `json:"reason"`
			inTask
		}) (string, error) {
			var v check
			v.path("path", &a.Path, true)
			v.text("reason", &a.Reason, MaxReason, true)
			if v.err != nil {
				return "", v.err
			}
			if err := s.cfg.Backend.RequestFolder(ctx, c, FolderRequest{Path: a.Path, Reason: a.Reason}); err != nil {
				return "", err
			}
			return "The user sees a card. You will be told what they decide, do not try the folder before that.", nil
		})
}
