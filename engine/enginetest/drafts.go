package enginetest

import (
	"context"
	"encoding/json"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/skill"
)

// OldDraft puts a skill a whale drafted into the database, with the request for
// the user's yes, as versions did in which whales drafted skills. message is
// what it was drafted from, and improves the skill it is a new text for, 0 for
// none. The card is there after the next start.
func (w *World) OldDraft(whaleID, message int64, c engine.SkillContent, improves int64) engine.SkillDraft {
	w.T.Helper()
	ctx, s := context.Background(), skill.NewStore(w.DB, time.Now)
	d, err := s.StartDraft(ctx, skill.NewDraft{Source: skill.Source{WhaleID: whaleID, FromID: message, ToID: message}, SkillID: improves})
	w.Must(err)
	d, err = s.FillDraft(ctx, d.ID, c, improves)
	w.Must(err)
	p := engine.SkillProposal{DraftID: d.ID, Improves: improves, Title: c.Title, Name: c.Name, Description: c.Description, Body: c.Body}
	for _, f := range c.Files {
		p.Files = append(p.Files, engine.ProposedFile{Path: f.Path, Text: string(f.Content)})
	}
	detail, err := json.Marshal(p)
	w.Must(err)
	_, err = approval.NewStore(w.DB, time.Now).Open(ctx, approval.New{
		WhaleID: whaleID, Kind: approval.KindApproval, Tool: engine.AskSkill, Summary: c.Description, Detail: detail, Standing: true,
	})
	w.Must(err)
	return d
}
