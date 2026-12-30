package live

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/whale"
)

type talks struct{ l *Live }

func (t talks) Watch(whaleID int64, n int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	l := t.l
	l.turn.Lock()
	defer l.turn.Unlock()
	k := l.talks[whaleID]
	if k == nil {
		k = l.newTalk(whaleID)
	}
	now, err := k.page(0, n)
	l.check("talk", err)
	l.talks[whaleID] = k
	id := k.hear(fn)
	return now, k.pace, func() {
		l.turn.Lock()
		defer l.turn.Unlock()
		delete(k.fns, id)
		if len(k.fns) == 0 && l.talks[whaleID] == k {
			delete(l.talks, whaleID)
		}
	}
}

func (t talks) Entries(whaleID, before int64, n int) []chat.Entry {
	l := t.l
	l.turn.Lock()
	defer l.turn.Unlock()
	k := l.talks[whaleID]
	if k == nil {
		k = l.newTalk(whaleID) // 没人在看，读完就扔
	}
	page, err := k.page(before, n)
	l.check("talk", err)
	return page
}

// keys 给没交出去的话留着它的号。同一句再按一次发送，还是同一个号，引擎就认得出
// 它是不是已经收下了，不会变成两句。每头鲸鱼各留各的，同一句话说给两头是两句。
type keys struct {
	mu   sync.Mutex
	kept map[int64]kept // 按鲸鱼
}

type kept struct {
	key   string
	draft chat.Draft
}

func (k *keys) of(whaleID int64, d chat.Draft) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if o, ok := k.kept[whaleID]; ok && reflect.DeepEqual(o.draft, d) {
		return o.key
	}
	if k.kept == nil {
		k.kept = map[int64]kept{}
	}
	o := kept{rand.Text(), d}
	k.kept[whaleID] = o
	return o.key
}

func (k *keys) gone(whaleID int64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.kept, whaleID)
}

func (t talks) Send(whaleID int64, d chat.Draft) error {
	return t.l.send(whaleID, d, func(o engine.Outgoing) error {
		_, err := t.l.eng.Send(t.l.ctx, whaleID, o)
		return err
	})
}

// ReplyOnCard 的话记在那张卡片自己的号下，和鲸鱼、任务的都分开。
func (t talks) ReplyOnCard(whaleID, entry int64, d chat.Draft) error {
	m, err := t.l.eng.Message(t.l.ctx, entry)
	if err != nil {
		return plain(err)
	}
	if m.Handoff == nil || m.WhaleID != whaleID {
		return plain(engine.ErrNoCard)
	}
	return t.l.sendIn(cardSlot-entry, m.Handoff.To.ID, d, func(o engine.Outgoing) error {
		_, err := t.l.eng.ReplyOnCard(t.l.ctx, entry, o)
		return err
	})
}

// cardSlot 是回复卡的号从哪里往下数，碰不到任务的号（负的任务号）。
const cardSlot = -1 << 48

// send 把一句话交给引擎。
func (l *Live) send(whaleID int64, d chat.Draft, give func(engine.Outgoing) error) error {
	return l.sendIn(whaleID, whaleID, d, give)
}

// sendIn 同 send，slot 是这句话的号记在谁名下：一头鲸鱼的对话，或者一个任务的经过。
func (l *Live) sendIn(slot, whaleID int64, d chat.Draft, give func(engine.Outgoing) error) error {
	done, err := l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	o := engine.Outgoing{Key: l.keys.of(slot, d), Text: d.Text, NewGoal: d.NewGoal}
	if o.Attachments, err = l.keep(whaleID, d.Attachments); err != nil {
		return plain(err)
	}
	if o.Spots, err = l.spots(whaleID, d.Points); err != nil {
		return plain(err)
	}
	if err := give(o); err != nil {
		if gone := (*engine.SpotsError)(nil); errors.As(err, &gone) {
			return unpointed(gone)
		}
		return plain(err)
	}
	l.keys.gone(slot)
	return nil
}

// TellInside 的话记在任务自己的号下，负数，和鲸鱼的分开。
func (t talks) TellInside(taskID int64, d chat.Draft) error {
	k, ok := board{t.l}.Task(taskID)
	if !ok {
		return &saying{locales.ErrorTaskGone}
	}
	defer t.l.now(dirt{tasks: map[int64]bool{taskID: true}})
	return t.l.sendIn(-taskID, k.Whale, d, func(o engine.Outgoing) error {
		_, err := t.l.eng.TellTask(t.l.ctx, taskID, o)
		return err
	})
}

func (t talks) Amend(whaleID, entry int64, d chat.Draft) error {
	was, err := t.l.eng.Message(t.l.ctx, entry)
	if err != nil {
		return plain(err)
	}
	return t.l.send(whaleID, d, func(o engine.Outgoing) error {
		o.Attachments = append(slices.Clone(was.Attachments), o.Attachments...)
		_, err := t.l.eng.Rewrite(t.l.ctx, entry, o)
		return err
	})
}

func (t talks) Retry(_, entry int64) error {
	done, err := t.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	return plain(t.l.eng.Retry(t.l.ctx, entry))
}

func (t talks) Private(path string) bool { return t.l.eng.Private(path) }

func (t talks) Undo(_, entry int64) error {
	return t.l.using(func() error { return t.l.eng.UndoMemory(t.l.ctx, entry) })
}

func (t talks) ChangeBack(_, entry int64) error {
	return t.l.using(func() error { return t.l.eng.RevertMatter(t.l.ctx, entry) })
}

func (t talks) Connected(whaleID int64, which string) error {
	return t.l.using(func() error { return t.l.eng.Connected(t.l.ctx, whaleID, which) })
}

func (t talks) Stop(whaleID int64) error {
	return t.l.using(func() error { return t.l.eng.Stop(t.l.ctx, whaleID) })
}

func (t talks) Search(q chat.Quest, n int) []chat.Hit {
	l := t.l
	if strings.TrimSpace(q.Text) == "" || n <= 0 {
		return nil
	}
	fail := func(err error) []chat.Hit {
		l.faults.tell(plain(reading(locales.ReadSearch, err)))
		return nil
	}
	found, err := l.eng.Search(l.ctx, engine.SearchQuery{
		Text: q.Text, WhaleID: q.Whale, Since: q.Since, Until: q.Until, Kinds: []engine.Kind{whale.KindUser, whale.KindWhale}, Limit: n,
	})
	if err != nil {
		return fail(err)
	}
	tasks := map[int64]int64{} // 卡片是哪个后台任务的
	var out []chat.Hit
	for _, f := range found {
		old, err := l.rewritten(f.Message)
		if err != nil {
			return fail(err)
		}
		if old {
			continue // 改过的旧话界面上看不到，点过去是空的
		}
		var text strings.Builder
		for _, p := range f.Snippet {
			text.WriteString(p.Text)
		}
		h := chat.Hit{Whale: f.Message.WhaleID, Entry: f.Message.ID, Card: f.Message.CardID, Text: oneLine(text.String()), At: f.Message.At}
		if h.Card != 0 {
			if tasks[h.Card] == 0 {
				card, err := l.eng.Message(l.ctx, h.Card)
				if err != nil {
					return fail(err)
				}
				tasks[h.Card] = card.Task.ID
			}
			h.Task = tasks[h.Card]
		}
		out = append(out, h)
	}
	slices.SortStableFunc(out, func(a, b chat.Hit) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.Entry, a.Entry)) })
	return out
}

// rewritten 报告一句话是不是后来改过。改的那句总是你的下一句。
func (l *Live) rewritten(m engine.Message) (bool, error) {
	if m.Kind != whale.KindUser {
		return false, nil
	}
	after := m.ID
	for {
		ms, err := l.eng.MessagesAfter(l.ctx, m.WhaleID, after, chunk)
		if err != nil {
			return false, err
		}
		for _, n := range ms {
			if n.Kind == whale.KindUser {
				return n.Amends == m.ID, nil
			}
		}
		if len(ms) < chunk {
			return false, nil
		}
		after = ms[len(ms)-1].ID
	}
}

// 附件。

// attachments 是一句话带的附件。量过多大的留着，正写着字时不能每次都读盘。
func (t *talk) attachments(m engine.Message) []chat.Attachment {
	if len(m.Attachments) == 0 {
		return nil
	}
	if as, ok := t.files[m.ID]; ok {
		return as
	}
	as := make([]chat.Attachment, len(m.Attachments))
	for i, a := range m.Attachments {
		as[i] = chat.Attachment{Name: a.Name, Path: a.Path, Size: a.Size, Folder: a.MIME == engine.FolderMIME, Shape: files.Shape{W: float32(a.Width), H: float32(a.Height)}}
		if as[i].Shape == (files.Shape{}) && !as[i].Folder { // not measured when it was sent
			as[i].Shape = files.Measure(a.Path)
		}
	}
	t.files[m.ID] = as
	return as
}

// keep 把附件收进这头鲸鱼的文件夹。你之后挪走、改掉原来那份，对话里的还是你给它的那份。
// 文件夹和正看着的那个文件不收，只记在哪。
func (l *Live) keep(whaleID int64, as []chat.Attachment) ([]engine.Attachment, error) {
	if len(as) == 0 {
		return nil, nil
	}
	l.mu.Lock()
	i := slices.IndexFunc(l.all, func(w engine.Whale) bool { return w.ID == whaleID })
	if i < 0 {
		l.mu.Unlock()
		return nil, whale.ErrWhaleNotFound
	}
	inbox := filepath.Join(l.all[i].Dir, engine.InboxDir)
	l.mu.Unlock()
	if err := os.MkdirAll(inbox, 0o700); err != nil {
		return nil, err
	}
	return keepIn(inbox, as)
}

func keepIn(inbox string, as []chat.Attachment) ([]engine.Attachment, error) {
	out := make([]engine.Attachment, len(as))
	for i, a := range as {
		if a.Folder { // 抄一份可能很大，而且你要它看的就是那一个
			out[i] = engine.Attachment{Name: a.Name, Path: a.Path, MIME: engine.FolderMIME}
			continue
		}
		path := a.Path
		if !a.InPlace {
			var err error
			if path, err = place(inbox, a); err != nil {
				return nil, told{func() string { return locales.ErrorAttach(a.Name, err.Error()) }, err}
			}
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, told{func() string { return locales.ErrorAttach(a.Name, err.Error()) }, err}
		}
		kind := mime.TypeByExtension(filepath.Ext(path))
		if kit.FileIcon(path) == kit.SymPhoto && info.Size() < sniffed {
			if kind, err = pictureType(path); err != nil {
				return nil, err
			}
		}
		out[i] = engine.Attachment{Name: a.Name, Path: path, Size: info.Size(), MIME: kind, Width: int(a.Shape.W), Height: int(a.Shape.H)}
	}
	return out, nil
}

// sniffed is how large a picture may be to go to the model as one.
const sniffed = 20 << 20

// pictureType tells what a picture is by what is in it, as its name may lie
// and the model refuses one of the wrong type.
func pictureType(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 512) // all DetectContentType looks at
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	return http.DetectContentType(head[:n]), nil
}

// place 把一个附件放进 dir，重名的后面加个数。同一个盘上只是记一笔，不占地方也不费时间。
func place(dir string, a chat.Attachment) (string, error) {
	ext := filepath.Ext(a.Name)
	stem := strings.TrimSuffix(filepath.Base(a.Name), ext)
	for i := 1; ; i++ {
		name := stem + ext
		if i > 1 {
			name = fmt.Sprintf("%s %d%s", stem, i, ext)
		}
		path := filepath.Join(dir, name)
		switch err := clone(a.Path, path); {
		case err == nil:
			return path, nil
		case errors.Is(err, fs.ErrExist):
			continue
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err := errors.Join(fill(f, a), f.Close()); err != nil {
			os.Remove(path)
			return "", err
		}
		return path, nil
	}
}

func fill(f *os.File, a chat.Attachment) error {
	from, err := os.Open(a.Path)
	if err != nil {
		return err
	}
	defer from.Close()
	_, err = f.ReadFrom(from)
	return err
}

// 草稿。

// draftEvery 是草稿隔多久写一次。
const draftEvery = 400 * time.Millisecond

// drafts 收着刚改过、还没写进数据库的草稿。
type drafts struct {
	l     *Live
	write gate // 写的时候拿着，先改的先写
	mu    sync.Mutex
	fresh map[int64]chat.Draft
	kick  chan struct{}
}

func (d *drafts) init(l *Live) {
	d.l, d.write, d.fresh, d.kick = l, make(gate, 1), map[int64]chat.Draft{}, make(chan struct{}, 1)
}

func (d *drafts) run() {
	for {
		select {
		case <-d.l.ctx.Done():
			return
		case <-d.kick:
		}
		select {
		case <-d.l.ctx.Done():
			return
		case <-time.After(draftEvery):
			d.flush()
		}
	}
}

func (d *drafts) flush() {
	d.write.Lock()
	defer d.write.Unlock()
	d.mu.Lock()
	fresh := d.fresh
	d.fresh = map[int64]chat.Draft{}
	d.mu.Unlock()
	for id, box := range fresh {
		err := d.l.eng.SaveDraft(d.l.ctx, id, toBox(box))
		if err != nil && !errors.Is(err, whale.ErrWhaleNotFound) { // 删掉的鲸鱼不用留草稿
			d.l.faults.tell(plain(told{func() string { return locales.ErrorDraftUnsaved(err.Error()) }, err}))
		}
	}
}

func (t talks) Draft(whaleID int64) chat.Draft {
	d := &t.l.drafts
	d.write.Lock()
	defer d.write.Unlock()
	d.mu.Lock()
	box, ok := d.fresh[whaleID]
	d.mu.Unlock()
	if ok {
		return box
	}
	kept, err := t.l.eng.Draft(t.l.ctx, whaleID)
	if err != nil {
		t.l.faults.tell(plain(reading(locales.ReadDraft, err)))
	}
	return fromBox(kept)
}

func (t talks) SaveDraft(whaleID int64, box chat.Draft) {
	box = chat.Draft{Text: box.Text, Attachments: box.Attachments}
	d := &t.l.drafts
	d.mu.Lock()
	d.fresh[whaleID] = box
	d.mu.Unlock()
	select {
	case d.kick <- struct{}{}:
	default:
	}
}

// toBox 是输入框里的样子，照引擎存草稿的写法。多大的图只在界面上量，不存。
func toBox(d chat.Draft) engine.Draft {
	out := engine.Draft{Text: d.Text}
	for _, a := range d.Attachments {
		f := engine.DraftFile{Attachment: engine.Attachment{Name: a.Name, Path: a.Path, Size: a.Size}, InPlace: a.InPlace}
		if a.Folder {
			f.MIME = engine.FolderMIME
		}
		out.Files = append(out.Files, f)
	}
	return out
}

// fromBox 是存下的草稿放回输入框的样子。
func fromBox(d engine.Draft) chat.Draft {
	out := chat.Draft{Text: d.Text}
	for _, f := range d.Files {
		a := chat.Attachment{Name: f.Name, Path: f.Path, Size: f.Size, Folder: f.MIME == engine.FolderMIME, InPlace: f.InPlace}
		if !a.Folder {
			a.Shape = files.Measure(f.Path)
		}
		out.Attachments = append(out.Attachments, a)
	}
	return out
}
