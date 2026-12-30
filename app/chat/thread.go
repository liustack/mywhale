package chat

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// page 是一次取多少条旧消息，near 是离最早一条还有几行时去取。
const (
	page = 120
	near = 30
)

// line 是对话里的一行。entry 换了整条才重画，正文自己长，不惊动别的。
type line struct {
	id    int64
	kind  Kind
	entry *ui.Signal[Entry]
	rev   *ui.Signal[int] // 整条换过几次
	text  *ui.Signal[string]
	done  *ui.Signal[bool]
	open  *ui.Signal[bool] // 工具活动展开了没有
	prev  *ui.Signal[*line]
	named *whales.Amending // 起名那一行改到一半的样子
	el    ui.Element
	fresh bool      // 刚刚变过，还没画出来
	took  bool      // 来的时候末尾正写着「在想」，它占了那一行的地方
	heard int       // 正文念到哪了，读屏用
	names []mention // 正文里点到的文件，read 是看的哪一版
	read  string
	// sought 是搜到这一条用的词，mark 标出它们。seeking 是还没滚到标出的地方。
	sought  *ui.Signal[string]
	seeking *ui.Signal[bool]
	mark    *ui.TextHighlight
}

func newLine(e Entry, prev *line) *line {
	l := &line{
		sought: ui.NewSignal(""), seeking: ui.NewSignal(false),
		id: e.ID, kind: e.Kind, entry: ui.NewSignalFunc(e, nil), rev: ui.NewSignal(0),
		text: ui.NewSignal(e.Text), done: ui.NewSignal(!e.Writing),
		open: ui.NewSignal(false), named: whales.NewAmending(), prev: ui.NewSignal(prev), heard: len(e.Text),
	}
	l.mark = &ui.TextHighlight{
		Color: theme.Found, CurrentColor: theme.Found,
		Terms: func() []string { return strings.Fields(l.sought.Get()) },
		// 第一处是当前的那一处，画面跟过去。到过一次就不再拽着。
		Current: func() int {
			if l.seeking.Get() {
				return 0
			}
			return -1
		},
	}
	return l
}

func (l *line) set(e Entry) {
	l.entry.Set(e)
	l.text.Set(e.Text)
	l.done.Set(!e.Writing)
	l.fresh = true
	l.rev.Update(func(n int) int { return n + 1 })
}

// Spot 是对话里的一个位置：停在哪一条，那一条往上滚掉了多少。零值就是在底部。
type Spot struct {
	Entry  int64
	Offset float32
}

// Thread 是一头鲸鱼的对话在界面上的样子。换到别的鲸鱼再回来还是同一个，
// 滚到哪、展开了什么、草稿写了一半，都在。
type Thread struct {
	Whale int64
	// Text、Files 和 Points 是没发出去的草稿。
	Text   *ui.Signal[string]
	Files  *ui.Signal[[]Attachment]
	Points *ui.Signal[[]kit.Pointed]
	// NewGoal 是输入框前面挂着「新目标」，发出去的是一个新目标。Goals 报告这条对话收不收新目标，只有小鲸的收。
	NewGoal *ui.Signal[bool]
	Goals   func() bool
	Pace    *ui.Signal[Pace]
	// drafting 是它正写着、写完才动手的那一步，见 Event。
	drafting *ui.Signal[Step]
	// tail 是末尾说还在干的那一行，跟在 room 这一条后面占着地方，0 是没有。hushed 是安静得够久，它有话说。
	tail   *line
	room   *ui.Signal[int64]
	hushed *ui.Signal[bool]
	// News 是你翻在上面时底下新到了几条。
	News *ui.Signal[int]

	src   Conversations
	lines *ui.Signal[[]*line]
	byID  map[int64]*line
	list  *ui.ListElement[*line, int64]
	field *ui.TextAreaElement
	// pick 是对话里选中的那一段，底下没有输入框就是 nil。
	pick *kit.Choice
	// typing 是光标在不在输入框里。
	typing *ui.Signal[bool]
	whole  bool // 旧消息都取完了
	beside bool // 在一个文件底下，见 About
	// at 是离开时停在哪，nudge 是回来时还要补滚多少。
	at    Spot
	nudge float32
	// amending 是正在改的那一句，0 是没在改。
	amending int64
	// missed 是你不在时出了哪些事，画成一行，离开这条对话就没了。aimed 是这趟来已经有要停的地方。
	missed *ui.Signal[whales.Missed]
	aimed  bool
	// seek 是最近一次搜过来停的那一条。
	seek   *line
	pasted int
	// found 是话里点到的文件里查实了的，md 是照它排的。
	found *ui.Signal[map[mention]string]
	md    *markdown.Options
	// say 让读屏念一句，对话开在眼前时才有。
	say func(string)
	// submit 接手按下发送，skipped 接手贴进来又加不进来的，都是小面板才有，见 Quick。
	submit  func()
	skipped func(n int)
}

// NewThread 取一头鲸鱼最近的对话，并跟着它变。post 把别的协程来的变化送回界面。
func NewThread(src Conversations, whale int64, post func(func())) (t *Thread, stop func()) {
	box := src.Draft(whale)
	t = &Thread{
		Whale: whale, src: src, byID: map[int64]*line{},
		Text: ui.NewSignal(box.Text), NewGoal: ui.NewSignal(false), Goals: func() bool { return false }, Files: ui.NewSignalFunc(box.Attachments, nil), Points: ui.NewSignalFunc([]kit.Pointed(nil), nil),
		News: ui.NewSignal(0), typing: ui.NewSignal(false), found: newFound(), drafting: ui.NewSignalFunc(Step{}, nil), room: ui.NewSignal[int64](0), hushed: ui.NewSignal(false), missed: ui.NewSignalFunc(whales.Missed{}, nil),
	}
	now, pace, stop := src.Watch(whale, page, func(ev Event) { post(func() { t.apply(ev) }) })
	t.Pace, t.lines = ui.NewSignal(pace), ui.NewSignalFunc(t.fill(now), nil)
	return t, stop
}

// older 取更早的一页接在上面。
func (t *Thread) older() {
	if t.whole {
		return
	}
	now := t.lines.Peek()
	var before int64
	if len(now) > 0 {
		before = now[0].id
	}
	t.setLines(append(t.fill(t.src.Entries(t.Whale, before, page)), now...))
}

// fill 把取回来的一页变成行。
func (t *Thread) fill(es []Entry) []*line {
	t.whole = len(es) < page
	out := make([]*line, len(es))
	var prev *line
	for i, e := range es {
		prev = newLine(e, prev)
		t.byID[e.ID], out[i] = prev, prev
	}
	return out
}

func (t *Thread) setLines(ls []*line) {
	var prev *line
	for _, l := range ls {
		if l.prev.Peek() != prev {
			l.prev.Set(prev)
		}
		prev = l
	}
	t.lines.Set(ls)
}

func (t *Thread) apply(ev Event) {
	switch ev.What {
	case Added:
		if t.byID[ev.Entry.ID] != nil {
			return
		}
		l := newLine(ev.Entry, nil)
		l.took = t.hushed.Peek()
		t.byID[l.id] = l
		if t.list != nil && !ui.Untrack(t.list.AtEnd) && l.kind != User {
			t.News.Update(func(n int) int { return n + 1 })
		}
		t.setLines(append(slices.Clone(t.lines.Peek()), l))
		l.heard = 0
		t.speak(l)
	case Changed:
		switch l := t.byID[ev.Entry.ID]; {
		case l == nil:
		case l.kind != ev.Entry.Kind: // 例行任务刚到点是一句话，跑起来变成一张卡片
			ls := slices.Clone(t.lines.Peek())
			now := newLine(ev.Entry, nil)
			ls[slices.Index(ls, l)] = now
			t.byID[now.id] = now
			t.setLines(ls)
		default:
			l.set(ev.Entry)
			t.speak(l)
		}
	case Grew:
		if l := t.byID[ev.Entry.ID]; l != nil {
			l.text.Set(l.text.Peek() + ev.Text)
			t.speak(l)
		}
	case Removed:
		delete(t.byID, ev.Entry.ID)
		t.setLines(slices.DeleteFunc(slices.Clone(t.lines.Peek()), func(l *line) bool { return l.id == ev.Entry.ID }))
	case Paced:
		t.Pace.Set(ev.Pace)
	case Drafting:
		t.drafting.Set(ev.Step)
	case Boxed:
		if t.Text.Peek() == "" && len(t.Files.Peek()) == 0 {
			box := t.src.Draft(t.Whale)
			t.Text.Set(box.Text)
			t.Files.Set(box.Attachments)
		}
	}
}

// speak 让读屏把新来的话念出来。还在写的念到最近一句说完的地方，不逐字打断。
func (t *Thread) speak(l *line) {
	text := l.text.Peek()
	end := len(text)
	if !l.done.Peek() {
		end = l.heard + sentences(text[min(l.heard, len(text)):])
	}
	if l.heard >= end {
		return
	}
	if words := spoken(text[l.heard:end]); t.say != nil && words != "" && (l.kind == Whale || l.kind == Notice) {
		t.say(words)
	}
	l.heard = end
}

// sentences 是 text 里说完了的那几句一共多长。
func sentences(text string) int {
	end := 0
	for i, r := range text {
		after := i + utf8.RuneLen(r)
		switch r {
		case '。', '！', '？', '\n': // i18n: 认句子的末尾
			end = after
		case '.', '!', '?':
			// 「1. 」是编号，不是一句的末尾。
			if after < len(text) && text[after] == ' ' && (i == 0 || text[i-1] < '0' || text[i-1] > '9') {
				end = after
			}
		}
	}
	return end
}

// marks 是排版用的记号，念出来是噪音。
var fence = regexp.MustCompile("(?m)^```.*$")
var marks = strings.NewReplacer("**", "", "`", "", "|", " ", "### ", "", "## ", "", "# ", "", "---", "")

func spoken(text string) string {
	return strings.Join(strings.Fields(marks.Replace(fence.ReplaceAllString(text, ""))), " ")
}

// Send 把草稿发出去，并回到最新。没交出去就说一声，草稿留在原处，返回 false。
func (t *Thread) Send(text string) bool {
	if rest, ok := t.command(text); ok {
		t.NewGoal.Set(true)
		if text = rest; trim(text) == "" {
			return true // 只打了命令：「新目标」挂上，接着说
		}
	}
	d := Draft{Text: trim(text), Attachments: t.Files.Peek(), Points: t.clean(), NewGoal: t.NewGoal.Peek() && t.amending == 0}
	if d.Empty() {
		return false
	}
	if err := t.Give(d); err != nil {
		if t.refused(err) {
			return false
		}
		kit.Tell(locales.ChatUnsent(), err)
		return false
	}
	return true
}

// Give 把 d 发出去，成了就清掉草稿、回到最新。没交出去的，草稿留在原处。
func (t *Thread) Give(d Draft) error {
	var err error
	if t.amending != 0 {
		err = t.src.Amend(t.Whale, t.amending, d)
	} else {
		err = t.src.Send(t.Whale, d)
	}
	if err != nil {
		return err
	}
	t.amending = 0
	t.Text.Set("")
	t.Files.Set(nil)
	t.Points.Set(nil)
	t.NewGoal.Set(false)
	t.ToLatest()
	return nil
}

// OpenGoal 在输入框前面挂上「新目标」，光标放进去。
func (t *Thread) OpenGoal() {
	t.NewGoal.Set(true)
	t.Focus()
}

// command 认出开头的 /新目标：熟手不用按钮也能开一个新目标。英文的 /new-goal 哪种语言都认。
// 认出来就给回后面那半句。
func (t *Thread) command(text string) (rest string, ok bool) {
	if t.amending != 0 || !t.Goals() {
		return text, false
	}
	head := strings.TrimLeft(text, " \t\n")
	for _, word := range []string{locales.ChatNewGoalCommand(), "new-goal"} {
		after, found := strings.CutPrefix(head, "/"+word)
		if found && (after == "" || strings.ContainsRune(" \t\n", rune(after[0]))) {
			return after, true
		}
	}
	return text, false
}

// Latest 是最近的、can 说行的那一条，跟着它变。没有就是 false。
func (t *Thread) Latest(can func(Entry) bool) (Entry, bool) {
	ls := t.lines.Get()
	for i := len(ls) - 1; i >= 0; i-- {
		if e := ls[i].entry.Get(); can(e) {
			return e, true
		}
	}
	return Entry{}, false
}

// Focus 把光标放回输入框。
func (t *Thread) Focus() {
	if t.field != nil {
		t.field.Focus()
	}
}

// Newest 是最近的、can 说行的那一条，没有就是 0。
func (t *Thread) Newest(can func(Entry) bool) int64 {
	ls := t.lines.Get()
	for i := len(ls) - 1; i >= 0; i-- {
		if can(ls[i].entry.Get()) {
			return ls[i].id
		}
	}
	return 0
}

// Stop 让鲸鱼停下。
func (t *Thread) Stop() {
	if t.Pace.Peek().CanStop() {
		kit.Tell(locales.ChatNotStopped(), t.src.Stop(t.Whale))
	}
}

// ToLatest 回到最新一条。
func (t *Thread) ToLatest() {
	t.News.Set(0)
	if t.list != nil {
		t.list.ScrollToEnd()
	}
}

// fixed 是说过的话改不了的那种对话。
type fixed interface{ Amends() bool }

// Amend 把你的上一句放回输入框改，返回有没有这样一句。
func (t *Thread) Amend() bool {
	if f, ok := t.src.(fixed); ok && !f.Amends() {
		return false
	}
	ls := t.lines.Peek()
	for i := len(ls) - 1; i >= 0; i-- {
		if l := ls[i]; l.kind == User {
			t.amending = l.id
			// 当成一次编辑写进去，光标落在末尾，撤销也能回去。
			t.field.ReplaceText(0, utf8.RuneCountInString(t.Text.Peek()), l.text.Peek())
			t.field.Focus()
			return true
		}
	}
	return false
}

// Miss 说你不在时出了哪些事，对话停到你离开的那一处。已经有要停的地方就不动。
func (t *Thread) Miss(m whales.Missed) {
	for !t.whole && len(t.lines.Peek()) > 0 && t.lines.Peek()[0].id > m.After {
		t.older()
	}
	t.missed.Set(m)
	i := slices.IndexFunc(t.lines.Peek(), func(l *line) bool { return l.id > m.After })
	switch {
	case i < 0 || t.aimed:
	case t.list == nil: // 还没画出来，画的时候停到那里
		t.at = Spot{Entry: t.lines.Peek()[i].id}
	default:
		t.list.ScrollTo(i, s.Start)
	}
}

// Leave 说你离开了这条对话，那一行看过了就没了。
func (t *Thread) Leave() {
	t.missed.Set(whales.Missed{})
	t.aimed = false
}

// Reveal 滚到某一条，没取到就往前取。
func (t *Thread) Reveal(entry int64) bool {
	t.aimed = true
	if !t.fetch(entry) || t.list == nil {
		return false
	}
	t.list.ScrollTo(slices.Index(t.lines.Peek(), t.byID[entry]), center)
	return true
}

// Land 停到等你定的头一件上，没取到就往前取。返回有没有这样一件。
func (t *Thread) Land() bool {
	t.aimed = true
	for {
		i := slices.IndexFunc(t.lines.Peek(), func(l *line) bool { return waits(l.entry.Peek()) })
		if i >= 0 && t.list != nil {
			t.list.ScrollTo(i, center)
			return true
		}
		if t.whole || t.list == nil {
			return false
		}
		t.older()
	}
}

// waits 报告一条是不是在等你定。推迟了的不算。
func waits(e Entry) bool {
	switch e.Kind {
	case Approval:
		return e.Request.Open()
	case Question:
		return e.Question.Open()
	}
	return false
}

// leading 是任务这会儿做到的那一步：最近报的一句进度。在等你、在停、没在做的时候没有。
func (t *Thread) leading() *line {
	if t.Pace.Get() != Busy {
		return nil
	}
	var last *line
	for _, l := range t.lines.Get() {
		if waits(l.entry.Get()) {
			return nil
		}
		if l.kind == Progress {
			last = l
		}
	}
	return last
}

// led 报告一条是不是紧跟在正转着的那句进度底下：转圈归那一句，这一条不再转一个。
func (t *Thread) led(l *line) bool {
	at := t.leading()
	return at != nil && at == l.prev.Get()
}

// Seek 同 Reveal，再滚到那一条里写着 words 的地方并标出来。一条话可能比一屏还高。
// 上次搜过来标的字这时抹掉。
func (t *Thread) RevealWords(entry int64, words string) bool {
	if !t.Reveal(entry) {
		return false
	}
	if t.seek != nil {
		t.seek.sought.Set("")
	}
	t.seek = t.byID[entry]
	t.seek.sought.Set(words)
	t.seek.seeking.Set(true)
	return true
}

// fetch 往前取，直到有这一条。
func (t *Thread) fetch(entry int64) bool {
	for t.byID[entry] == nil && !t.whole {
		t.older()
	}
	return t.byID[entry] != nil
}

// Waiting 是离底部最近的一张还没决定的审批，Cmd+Return 和 Cmd+Delete 作用在它上面。
// 没有就是 0。卡住、没守住的不算，它们等的是你回一句话。
func (t *Thread) Waiting() int64 { return t.Due().ID }

// Due 是那一张审批，都定了就是零值。
func (t *Thread) Due() approvals.Request {
	ls := t.lines.Get()
	for i := len(ls) - 1; i >= 0; i-- {
		if ls[i].kind != Approval {
			continue
		}
		if r := ls[i].entry.Get().Request; r.Open() && r.Answers() {
			return *r
		}
	}
	return approvals.Request{}
}

// InSight 报告一张审批是不是就在眼前。
func (t *Thread) InSight(request int64) bool {
	i := t.asked(request)
	if i < 0 || t.list == nil {
		return false
	}
	first, last := t.list.Visible()
	return first <= i && i < last
}

// Ask 滚到一张审批那里。
func (t *Thread) Ask(request int64) {
	t.aimed = true
	if i := t.asked(request); i >= 0 && t.list != nil {
		t.list.ScrollTo(i, s.Center)
	}
}

func (t *Thread) asked(request int64) int {
	return slices.IndexFunc(t.lines.Peek(), func(l *line) bool { return l.kind == Approval && l.entry.Peek().Request.ID == request })
}

// Find 是正文里带 query 的那些条，旧的在前。
func (t *Thread) Find(query string) []int64 {
	if query == "" {
		return nil
	}
	var out []int64
	for _, l := range t.lines.Get() {
		if contains(l.text.Get(), query) {
			out = append(out, l.id)
		}
	}
	return out
}

// apart 报告两条之间要不要写时间：换了一天，或者隔得久。
func apart(prev, l *line) bool {
	if prev == nil {
		return true
	}
	a, b := prev.entry.Peek().At, l.entry.Peek().At
	return a.YearDay() != b.YearDay() || a.Year() != b.Year() || b.Sub(a) > 40*time.Minute
}

// EntryOf 是一个后台任务的卡片在哪一条，没有就是 0。
func (t *Thread) EntryOf(task int64) int64 {
	for _, l := range t.lines.Peek() {
		if l.kind == Task && l.entry.Peek().Task == task {
			return l.id
		}
	}
	return 0
}

// lastNamed 报告一条是不是最近的一次起名。
func (t *Thread) lastNamed(id int64) bool {
	for _, l := range slices.Backward(t.lines.Get()) {
		if l.kind == Notice && l.entry.Get().Matter != nil {
			return l.id == id
		}
	}
	return false
}

// last 报告一条是不是最后一条。
func (t *Thread) last(id int64) bool {
	ls := t.lines.Get()
	return len(ls) > 0 && ls[len(ls)-1].id == id
}

// Empty 报告还没说过话。
func (t *Thread) Empty() bool { return len(t.lines.Get()) == 0 }

// Asking 是离底部最近的一个还没答的提问，数字键选的是它。
func (t *Thread) Asking() (q approvals.Question, ok bool) {
	ls := t.lines.Get()
	for i := len(ls) - 1; i >= 0; i-- {
		if ls[i].kind != Question {
			continue
		}
		if q := *ls[i].entry.Get().Question; q.Open() {
			return q, true
		}
	}
	return q, false
}
