package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// The application carries these requests out itself, once the user agrees. No
// call of dsh waits for them, so they last until they are decided. The names
// are in Ask.Tool, and Ask.Args holds a proposal or a folderWish.
const (
	AskNewWhale = "whale_propose"
	AskFolder   = "folder_request"
)

// maxProposals is how many whales can be proposed at a time.
const maxProposals = 3

type proposal struct {
	Name    string `json:"name"`
	Duty    string `json:"duty"`
	Message string `json:"message"` // what the new whale begins with, see begin
	// ByUser says that the user wrote the codename and the goal on the card.
	ByUser bool `json:"by_user,omitempty"`
	// Blank is a card the user opened with New Goal that the whale has not
	// written on yet.
	Blank bool `json:"blank,omitempty"`
	// Files are what the user gave with what the whale read in the turn it
	// proposed in. They go along to the new whale.
	Files []Attachment `json:"files,omitempty"`
}

// ErrProposalEmpty refuses to make a whale of a card for a new goal that has no
// codename or no goal yet.
var ErrProposalEmpty = errors.New("engine: a new goal needs a codename and a goal")

// draftGoal puts the card of a new goal into the chat of the main whale as the
// user asks for one, with nothing on it yet: what the whale proposes fills it
// in, see ProposeWhale. Until then it waits for nobody, and the new whale would
// begin with what the user said. It runs on the goroutine of the conversation.
func (c *conversation) draftGoal(said string) error {
	e := c.e
	detail, err := json.Marshal(proposal{Message: said, Blank: true})
	if err != nil {
		return err
	}
	r, err := e.approvals.Open(e.ctx, approval.New{WhaleID: c.whale, Kind: askApproval, Tool: AskNewWhale, Detail: detail, Standing: true, Drafting: true})
	if err != nil {
		return err
	}
	c.showRequest(r) // the user is looking at it: it is theirs, there is nothing to tell
	return nil
}

// draft is the card of a new goal of a whale that it has not written on yet,
// if there is one. The user may have written on it already.
func draft(undecided []approval.Request, whaleID int64) (approval.Request, proposal, bool) {
	for _, r := range undecided {
		var p proposal
		if r.Tool == AskNewWhale && r.WhaleID == whaleID && r.TaskID == 0 && json.Unmarshal(r.Detail, &p) == nil && p.Blank {
			return r, p, true
		}
	}
	return approval.Request{}, proposal{}, false
}

// AmendProposal writes the codename and the goal on the card of a new goal as
// the user wants them. They are the user's then. The new whale begins with
// what was written for it all the same.
func (e *Engine) AmendProposal(ctx context.Context, askID int64, name, duty string) error {
	name, duty = strings.TrimSpace(name), strings.Join(strings.Fields(duty), " ")
	switch {
	case name == "" || duty == "":
		return ErrProposalEmpty
	case whale.NameWidth(name) > whale.MaxNameWidth:
		return whale.ErrNameTooLong
	}
	r, err := e.approvals.Get(ctx, askID)
	if err != nil {
		return err
	}
	if r.Tool != AskNewWhale {
		return fmt.Errorf("engine: request %d is no new goal", askID)
	}
	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return err
	}
	for _, w := range all {
		if strings.EqualFold(oneLine(w.Name), oneLine(name)) {
			return whale.ErrNameTaken
		}
	}
	var p proposal
	if err := json.Unmarshal(r.Detail, &p); err != nil {
		return err
	}
	if p.Name == name && p.Duty == duty {
		return nil
	}
	p.Name, p.Duty, p.ByUser = name, duty, true
	return e.amendProposal(ctx, r, p, false)
}

// amendProposal writes a card for a new goal anew and shows it so. tell is for
// the whale that has written on it: the user hears of it as of a new card.
func (e *Engine) amendProposal(ctx context.Context, r approval.Request, p proposal, tell bool) error {
	detail, err := json.Marshal(p)
	if err != nil {
		return err
	}
	c, err := e.conversation(r.WhaleID)
	if err != nil {
		return err
	}
	return c.call(ctx, func() error {
		now, err := e.approvals.Amend(e.ctx, r.ID, p.Duty, detail)
		if err != nil {
			return err
		}
		if card, ok := e.cards.Load(r.ID); ok {
			c.changed(card.(int64))
			if tell {
				c.needsUser(now, card.(int64))
			}
		}
		return nil
	})
}

// madeFor is the key of the whale a proposal becomes.
func madeFor(r approval.Request) string { return fmt.Sprintf("proposal-%d", r.ID) }

// madeOf gives the whale that came of a request, 0 for none.
func (e *Engine) madeOf(ctx context.Context, r approval.Request) (int64, error) {
	if r.Tool != AskNewWhale || r.Status != approval.Allowed {
		return 0, nil
	}
	w, err := e.whales.WhaleByKey(ctx, madeFor(r))
	if errors.Is(err, whale.ErrWhaleNotFound) {
		return 0, nil
	}
	return w.ID, err
}

type folderWish struct {
	Path string `json:"path"`
}

// ProposedWhale gives the whale that came of a proposal the user agreed to, by
// the number of the Ask, and 0 for none.
func (e *Engine) ProposedWhale(ctx context.Context, askID int64) (int64, error) {
	r, err := e.approvals.Get(ctx, askID)
	if err != nil {
		return 0, err
	}
	return e.madeOf(ctx, r)
}

func (b backend) ProposeWhale(ctx context.Context, c tools.Caller, p tools.Proposal) error {
	at, err := b.e.locate(ctx, c, AskNewWhale)
	if err != nil {
		return err
	}
	all, err := b.e.whales.Whales(ctx, true)
	if err != nil {
		return err
	}
	for _, w := range all {
		if !strings.EqualFold(oneLine(w.Name), oneLine(p.Name)) {
			continue
		}
		if w.Hidden {
			return refuse("There is a goal with the codename %s that the user has wrapped up. Its whale comes back, with all it knows, when they speak to it. Tell them so if this belongs there, or propose another codename.", p.Name)
		}
		return refuse("There is a goal with the codename %s already, see whale_list. Ask its whale, or propose another codename.", p.Name)
	}
	files, err := b.e.heardFiles(ctx, at)
	if err != nil {
		return err
	}
	drafts, err := b.e.approvals.Drafts(ctx, at.whale)
	if err != nil {
		return err
	}
	pending, err := b.e.approvals.Pending(ctx)
	if err != nil {
		return err
	}
	if r, had, ok := draft(append(drafts, pending...), at.whale); ok && at.task == 0 {
		if !had.ByUser { // what the user wrote on it stays
			had.Name, had.Duty = oneLine(p.Name), p.Duty
		}
		had.Message, had.Files, had.Blank = p.Message, files, false
		return b.e.amendProposal(ctx, r, had, true)
	}
	return b.e.request(ctx, at, AskNewWhale, p.Duty, proposal{Name: oneLine(p.Name), Duty: p.Duty, Message: p.Message, Files: files}, func(pending []approval.Request) error {
		for _, r := range pending {
			var had proposal
			if json.Unmarshal(r.Detail, &had) == nil && strings.EqualFold(had.Name, oneLine(p.Name)) {
				return refuse("The user is looking at that proposal already. Wait for what they say.")
			}
		}
		if len(pending) >= maxProposals {
			return refuse("The user has %d proposals to look at already. Wait for what they say.", len(pending))
		}
		return nil
	})
}

func (b backend) RequestFolder(ctx context.Context, c tools.Caller, r tools.FolderRequest) error {
	e := b.e
	at, err := e.locate(ctx, c, AskFolder)
	if err != nil {
		return err
	}
	real, err := realFolder(r.Path)
	if err != nil {
		return refuse("There is no folder %s. Check the path.", r.Path)
	}
	w, err := e.whales.Whale(ctx, c.WhaleID)
	if err != nil {
		return err
	}
	if w.Permission == whale.PermissionReadOnly {
		return refuse("The user wants to be asked before every change you make, so a folder would not help, and you need none. Make the change itself, also in a chat: the app shows it to them first, and it is done once they say yes.")
	}
	if e.inWorkingFolder(c.WhaleID, real) {
		return refuse(workingFolder, r.Path)
	}
	if ok, err := e.canWrite(ctx, c.WhaleID, real); err != nil {
		return err
	} else if ok {
		return refuse("%s is open to you already. To change anything in it, start a task there with task_start and folder.", r.Path)
	}
	if _, err := e.usable(real); errors.Is(err, ErrOwnFolder) {
		return refuse("%s holds the records of this app, which no whale may write to. Ask for a narrower folder.", real)
	} else if err != nil {
		return err
	}
	return e.request(ctx, at, AskFolder, r.Reason, folderWish{real}, func(pending []approval.Request) error {
		for _, r := range pending {
			var had folderWish
			if r.WhaleID == c.WhaleID && json.Unmarshal(r.Detail, &had) == nil && had.Path == real {
				return refuse("The user is looking at that request already. Wait for what they say.")
			}
		}
		return nil
	})
}

// request puts a card in front of the user, in the chat also when a long task
// asks. check sees the pending ones of the same sort.
func (e *Engine) request(ctx context.Context, at live, tool, reason string, args any, check func([]approval.Request) error) error {
	detail, err := json.Marshal(args)
	if err != nil {
		return err
	}
	main, err := e.conversation(at.whale)
	if err != nil {
		return err
	}
	return main.call(ctx, func() error {
		all, err := e.approvals.Pending(e.ctx)
		if err != nil {
			return err
		}
		if err := check(slices.DeleteFunc(all, func(r approval.Request) bool { return r.Tool != tool || !r.Standing })); err != nil {
			return err
		}
		r, err := e.approvals.Open(e.ctx, approval.New{
			WhaleID: at.whale, TaskID: at.task, Kind: askApproval, Tool: tool, Summary: reason, Detail: detail, Standing: true,
		})
		if err != nil {
			return err
		}
		main.showRequest(r)
		if id, ok := e.cards.Load(r.ID); ok {
			main.needsUser(r, id.(int64))
		}
		if w := e.worker(at.task); w != nil {
			w.post(func() {
				w.work.waitFor[r.ID] = true
				w.publish()
			})
		}
		return nil
	})
}

// begin hands what this whale wrote to the one it proposed, for that one to
// begin with at once, as the user agreed to it. It goes as a forward, with the
// user there, and is shown as this whale's words. Once the new whale has it, it
// leaves the input box there, and this whale hears how it went: told is called
// on its goroutine with whether the new one took it.
func (c *conversation) begin(made Whale, text string, files []Attachment, told func(begun bool)) error {
	e := c.e
	from, err := e.whales.Whale(e.ctx, c.whale)
	if err != nil {
		return err
	}
	h := handoffRow{
		Handoff: Handoff{From: HandoffSide{from.ID, from.Name}, To: HandoffSide{made.ID, made.Name}, Status: HandoffOpen, Text: text, Forward: true, Opening: true, Files: files},
		depth:   1,
	}
	if err := e.store.addHandoff(e.ctx, &h, e.now()); err != nil {
		return err
	}
	if to := e.of(who{whale: made.ID}); to != nil && to.post(func() {
		took := to.takeRequest(h) == noAnswer{}
		if took {
			to.check(e.SaveDraft(e.ctx, made.ID, Draft{}))
		}
		c.post(func() { told(took) })
	}) {
		return nil
	}
	e.turnAway(h, noAnswer{HandoffNoWhale, ""})
	told(false)
	return nil
}

// heardFiles are what the user gave with what the whale read in this turn.
// They go along with what it passes on of the turn: a proposal, a request or a
// forward to another whale.
func (e *Engine) heardFiles(ctx context.Context, at live) ([]Attachment, error) {
	var files []Attachment
	for _, id := range at.heard {
		m, err := e.whales.Message(ctx, id)
		if err != nil {
			return nil, err
		}
		files = append(files, m.Attachments...)
	}
	return files, nil
}

// giveFiles gives one whale the files another one was given: a copy of what was
// kept for that one, in a folder of its own, and the rest where it is.
func (e *Engine) giveFiles(from, to int64, files []Attachment) ([]Attachment, error) {
	had, inbox := filepath.Join(e.whaleDir(from), InboxDir), filepath.Join(e.whaleDir(to), InboxDir)
	out := slices.Clone(files)
	for i, a := range out {
		if filepath.Dir(a.Path) != had {
			continue
		}
		if err := os.MkdirAll(inbox, 0o700); err != nil {
			return nil, err
		}
		path, err := copyInto(inbox, a.Path)
		if err != nil {
			return nil, err
		}
		out[i].ID, out[i].Path = 0, path
	}
	return out, nil
}

// copyInto copies a file into a folder under its name, or another one where
// that is taken, and says where.
func copyInto(dir, path string) (string, error) {
	src, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(filepath.Base(path), ext)
	for n := 1; ; n++ {
		to := filepath.Join(dir, base+ext)
		if n > 1 {
			to = filepath.Join(dir, fmt.Sprintf("%s %d%s", base, n, ext))
		}
		dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(dst, src); err != nil {
			dst.Close()
			return "", errors.Join(err, os.Remove(to))
		}
		return to, dst.Close()
	}
}

// showRequest puts the card of a request into the chat, or finds the one there
// is.
func (c *conversation) showRequest(r approval.Request) {
	c.add(whale.NewMessage{Kind: whale.KindApproval, Body: r.Summary, Ref: r.ID, ClientKey: fmt.Sprintf("request-%d", r.ID)})
}

// closeRequest shows in the chat that a request is decided.
func (c *conversation) closeRequest(id int64) {
	if card, ok := c.e.cards.LoadAndDelete(id); ok {
		c.changed(card.(int64))
	}
}

// grant does what a request asked for. It is done before the request counts as
// allowed: should the application go away in between, the user sees the card
// again, and not a yes that led to nothing.
func (c *conversation) grant(r approval.Request) error {
	if !r.Status.Undecided() {
		return approval.ErrDecided
	}
	e := c.e
	switch r.Tool {
	case AskNewWhale:
		var p proposal
		if err := json.Unmarshal(r.Detail, &p); err != nil {
			return err
		}
		if p.Name == "" || p.Duty == "" {
			return ErrProposalEmpty
		}
		made, err := e.CreateWhale(e.ctx, NewWhale{Name: p.Name, Duty: p.Duty, ByWhale: !p.ByUser, Seed: rand.Text(), Key: madeFor(r)})
		if err != nil {
			return err
		}
		files, err := e.giveFiles(c.whale, made.ID, p.Files)
		if err != nil {
			return err
		}
		// Kept in the input box until the new whale has it, files and all, so
		// that nothing of it is lost should the application go away in
		// between. The files lie where the new whale finds them already.
		box := Draft{Text: p.Message}
		for _, f := range files {
			box.Files = append(box.Files, DraftFile{Attachment: f, InPlace: true})
		}
		if err := e.SaveDraft(e.ctx, made.ID, box); err != nil {
			return err
		}
		if _, err := e.approvals.Allow(e.ctx, r.ID); err != nil {
			return err
		}
		if err := c.begin(made, p.Message, files, func(begun bool) { c.tellAsker(r, WhaleMadeText(made.ID, p.Name, begun), false) }); err != nil {
			return err
		}
	case AskFolder:
		var f folderWish
		if err := json.Unmarshal(r.Detail, &f); err != nil {
			return err
		}
		if real, err := realFolder(f.Path); err != nil || real != f.Path {
			return fmt.Errorf("%w: %s", ErrFolder, f.Path)
		}
		w, err := e.whales.Whale(e.ctx, c.whale)
		if err != nil {
			return err
		}
		if !slices.Contains(w.Folders, f.Path) {
			all := append(slices.Clone(w.Folders), f.Path)
			if err := e.UpdateWhale(e.ctx, c.whale, WhaleUpdate{Folders: &all}); err != nil {
				return err
			}
		}
		if _, err := e.approvals.Allow(e.ctx, r.ID); err != nil {
			return err
		}
		c.tellAsker(r, FolderText(f.Path, true, r.TaskID != 0), true)
	case AskReached:
		if err := c.reach(r); err != nil {
			return err
		}
	case AskStuck, AskMissed:
		return ErrTellsOnly
	case AskWake:
		if err := c.ringAgain(r); err != nil {
			return err
		}
	case AskRoutine:
		s, _ := stoppedRoutine(r)
		def, err := e.routines.Get(e.ctx, s.ID)
		if err != nil {
			return err
		}
		if err := e.letGoOn(e.ctx, def); err != nil {
			return err
		}
		if _, err := e.approvals.Allow(e.ctx, r.ID); err != nil {
			return err
		}
		e.routinesChanged(c.whale)
	default:
		return fmt.Errorf("engine: nothing to do for a request of %s", r.Tool)
	}
	c.closeRequest(r.ID)
	c.next()
	return nil
}

func (c *conversation) turnDown(r approval.Request) error {
	switch {
	case tellsOnly(r.Tool):
		return ErrTellsOnly
	case !slices.Contains([]string{AskRoutine, AskReached, AskNewWhale, AskFolder, AskWake}, r.Tool):
		return fmt.Errorf("engine: no way to turn down a request of %s", r.Tool)
	}
	if _, err := c.e.approvals.Deny(c.e.ctx, r.ID); err != nil {
		return err
	}
	c.closeRequest(r.ID)
	switch r.Tool {
	case AskRoutine, AskWake:
		return nil // no whale asked: what came in goes with the next message
	case AskReached:
		c.tellAsker(r, ReachedText(false), false)
	case AskNewWhale:
		var p proposal
		if err := json.Unmarshal(r.Detail, &p); err != nil {
			return err
		}
		if p.Name != "" { // a card nobody wrote on yet was the user's own
			c.tellAsker(r, WhaleTurnedDownText(p.Name), false)
		}
	case AskFolder:
		var f folderWish
		if err := json.Unmarshal(r.Detail, &f); err != nil {
			return err
		}
		c.tellAsker(r, FolderText(f.Path, false, r.TaskID != 0), false)
	}
	return nil
}

// tellAsker gives the answer to whoever asked. A long task goes on with it,
// and so does the chat with goOn. Otherwise it is told with the next message.
func (c *conversation) tellAsker(r approval.Request, text string, goOn bool) {
	rest := func(main *conversation) {
		if !goOn || r.TaskID != 0 {
			main.check(main.e.store.addNews(main.e.ctx, main.whale, "- "+text, false))
			return
		}
		main.outbox = append(main.outbox, outgoing{
			request: fmt.Sprintf("request-%d", r.ID), text: noteOpen + "\n" + text + " Go on with what you needed it for.\n" + noteClose,
			news: "- " + text, alone: true,
		})
		main.next()
	}
	if w := c.e.worker(r.TaskID); w != nil && w.post(func() {
		delete(w.work.waitFor, r.ID)
		if !w.work.atWork() || w.work.ending != nil {
			w.inChat(rest)
			return
		}
		w.work.nudged = false
		w.tell("request", noteOpen+"\n"+text+" Go on with the task.\n"+noteClose)
		w.next()
	}) {
		return
	}
	rest(c)
}

// reconcileRequests finds the cards of the requests that are still open.
func (e *Engine) reconcileRequests(ctx context.Context) error {
	all, err := e.approvals.Pending(ctx)
	if err != nil {
		return err
	}
	for _, r := range all {
		if !r.Standing {
			continue
		}
		e.byWhale[r.WhaleID].showRequest(r)
	}
	return nil
}
