package live

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 审批和提问。

type desk struct{ l *Live }

func (d desk) Approve(id int64) error {
	done, err := d.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	return plain(d.l.eng.Approve(d.l.ctx, id))
}

func (d desk) AmendProposal(id int64, codename, goal string) error {
	return d.l.using(func() error { return d.l.eng.AmendProposal(d.l.ctx, id, codename, goal) })
}

func (d desk) Proposed(ask int64) (whaleID int64) {
	id, err := d.l.eng.ProposedWhale(d.l.ctx, ask)
	if err != nil {
		d.l.faults.tell(plain(err))
	}
	return id
}

func (d desk) Trust(id int64) error {
	return d.l.using(func() error { return d.l.eng.TrustTool(d.l.ctx, id) })
}

func (d desk) Deny(id int64) error {
	return d.l.using(func() error { return d.l.eng.Deny(d.l.ctx, id) })
}

func (d desk) Later(id int64) (until time.Time, err error) {
	return until, d.l.using(func() (err error) { until, err = d.l.eng.Later(d.l.ctx, id); return err })
}

func (d desk) TakeUp(id int64) error {
	return d.l.using(func() error { return d.l.eng.TakeUp(d.l.ctx, id) })
}

func (d desk) TakeBrowser(whaleID int64) error { return browsers(d).Take(whaleID) }

func (d desk) Answer(id int64, picked []int, reply string) error {
	done, err := d.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	d.l.mu.Lock()
	a := d.l.waiting[id]
	d.l.mu.Unlock()
	var answers []string
	for _, i := range picked {
		if i >= len(a.Choices) {
			return plain(approval.ErrNotFound)
		}
		answers = append(answers, a.Choices[i].Label)
	}
	return plain(d.l.eng.Answer(d.l.ctx, id, append(answers, reply)...))
}

var verdicts = map[engine.AskStatus]approvals.Verdict{
	approval.Pending: approvals.Pending, approval.Drafting: approvals.Pending, approval.Allowed: approvals.Approved, approval.Denied: approvals.Denied,
	approval.Cancelled: approvals.Lapsed, approval.Expired: approvals.Lapsed,
}

// still 是一张等着定的审批要改的东西，头一次见到时是什么样就一直是什么样。
type still struct {
	files map[string]content
}

// content 是一个文件的内容，had 说有没有这个文件。
type content struct {
	text string
	had  bool
	err  error
}

func (s *still) read(path string) (text string, had bool, err error) {
	c, ok := s.files[path]
	if !ok {
		c.text, c.had, c.err = current(path)
		s.files[path] = c
	}
	return c.text, c.had, c.err
}

// stillOf 是一张审批要改的东西。定完的不留。
func (l *Live) stillOf(a engine.Ask) *still {
	if s, ok := l.stills[a.ID]; ok {
		return s
	}
	s := &still{files: map[string]content{}}
	if a.Status.Undecided() {
		l.stills[a.ID] = s
	}
	return s
}

// request 是一张审批在界面上的样子。等着定的那些只在第一次见到时读一遍要改的文件，
// 之后一直是那一份：卡片上看到什么，批准的就是什么。
// laid 是一张还没定的审批排好的样子，和排它时引擎给的那几样。新目标的卡片定之前还会改，改了就重排。
type laid struct {
	r          *approvals.Request
	text, args string
}

func (l *Live) request(a engine.Ask) *approvals.Request {
	if a.Status.Undecided() {
		if was, ok := l.asks[a.ID]; ok && was.text == a.Text && was.args == string(a.Args) {
			if !was.r.Later.Equal(a.Later) { // 推迟、回来都换一份，画着的那张才看得出变了
				now := *was.r
				now.Later = a.Later
				was.r = &now
			}
			return was.r
		}
		r := l.lay(a, true)
		l.asks[a.ID] = &laid{&r, a.Text, string(a.Args)}
		return &r
	}
	delete(l.asks, a.ID)
	delete(l.stills, a.ID)
	r := l.lay(a, false)
	r.Verdict = verdicts[a.Status]
	r.Again = a.Status == approval.Expired && !a.Unseen && r.Yours == nil // 等你做的那一回没了，再说做好了也没人接
	if a.Reapproved {
		r.Verdict, r.Again = approvals.Approved, false
	}
	return &r
}

// wider 是 dsh 写在理由前面的那一段：要放宽到哪一档。后面是鲸鱼自己写的为什么。
var wider = regexp.MustCompile(`^escalate sandbox to ([a-z-]+): *`)

// harmless 是 dsh 自己的工具里不影响做什么的参数，不用亮出来：说明、限时、和理由说的同一件事。
// 外面的工具参数叫这些名字也可能有后果，不在此列。
var harmless = []string{"description", "timeoutMs", "justification", "sandbox_permissions"}

// lay 把工具和它的参数排成卡片。认得的排成命令和改动，排不下的原文照登，一样都不藏。
// whole 是要不要连文件一起读，定完的卡片只剩标题，用不着。
func (l *Live) lay(a engine.Ask, whole bool) approvals.Request {
	r := approvals.Request{ID: a.ID, Whale: a.WhaleID, Why: a.Text, Verdict: approvals.Pending, Later: a.Later, At: a.At, Opaque: a.Unseen, Loses: !a.Loss.None()}
	if m := wider.FindStringSubmatch(a.Text); m != nil {
		r.Suggests, r.Why = oneLine(a.Text[len(m[0]):]), ""
		if m[1] == "danger-full-access" {
			r.Why = locales.ApprovalNoSandbox()
		}
	}
	home := l.dirOf(a.WhaleID)
	var args map[string]json.RawMessage
	if !a.Unseen && json.Unmarshal(a.Args, &args) != nil {
		r.Raw = string(a.Args) // 不是一组参数，整个照登
	}
	take := func(name string, to any) bool {
		raw, ok := args[name]
		if !ok || json.Unmarshal(raw, to) != nil {
			return false
		}
		delete(args, name)
		return true
	}
	if b := a.Browser; b != nil && b.Step != "" {
		title, ok := steps[b.Step]
		if !ok {
			title = locales.BrowserStepOther
		}
		r.Title, r.Why = title(b.Site), ""
		r.Yours = &approvals.Yours{SignIn: b.Step == engine.StepSignIn, Taken: b.Step == engine.StepTaken, What: oneLine(b.What)}
		return r
	}
	var path string
	abs := func() string { return within(home, path) }
	var now *still // 只有连文件一起读的时候才有，别处叫 lay 不用拿着 turn
	if whole {
		now = l.stillOf(a)
	}
	var missed error // 要改的文件现在读不了
	outside := false
	switch a.Tool {
	case "bash":
		r.Title = locales.ApprovalRun()
		if r.Loses {
			r.Title = losing(a.Loss, l.short)
		}
		var cmd, dir string
		if take("command", &cmd) {
			r.Commands = []string{cmd}
		}
		take("workdir", &dir)
		if dir != "" && !filepath.IsAbs(dir) {
			dir = filepath.Join(home, dir)
		}
		r.Dir = l.place(cmp.Or(dir, home), home, a.TaskID)
	case "write":
		take("file_path", &path)
		r.Title = locales.ApprovalWrite(filepath.Base(path))
		c := approvals.Change{Path: l.short(abs())}
		if take("content", &c.After) && whole {
			var had bool
			c.Before, had, missed = now.read(abs())
			if c.New = !had && missed == nil; !c.New {
				c.File = abs()
			}
			r.Changes = []approvals.Change{c}
		}
	case "edit":
		take("file_path", &path)
		r.Title = locales.ApprovalChange(filepath.Base(path))
		var from, to string
		var all bool
		if _, ok := args["old_string"]; ok && args["new_string"] != nil && take("old_string", &from) && take("new_string", &to) {
			take("replace_all", &all)
			if whole {
				c := approvals.Change{Path: l.short(abs()), File: abs(), Before: from, After: to}
				// 整个文件都在手上就给整份的前后，看得出改在哪。对不上就只给这一段。
				if text, had, err := now.read(abs()); err == nil && had && from != "" {
					switch n := strings.Count(text, from); {
					case all && n > 0:
						c.Before, c.After = text, strings.ReplaceAll(text, from, to)
					case n == 1:
						c.Before, c.After = text, strings.Replace(text, from, to, 1)
					}
				}
				r.Changes = []approvals.Change{c}
			}
		}
	case "apply_patch":
		files := patched(a.Args)
		r.Title = locales.ApprovalChangeSome(len(files))
		if len(files) == 1 {
			r.Title = locales.ApprovalChange(filepath.Base(files[0]))
		}
		if r.Loses { // 删掉哪几个写在前面，左栏放不下的是后半句
			r.Title = losing(a.Loss, filepath.Base)
			if kept := len(files) - len(a.Loss.Things[0].Targets); kept > 0 {
				r.Title = locales.StepJoin(r.Title, locales.ApprovalChangeSome(kept))
			}
		}
		if whole {
			var text string
			if json.Unmarshal(args["input"], &text) == nil {
				if cs, ok := l.changes(now, text, home); ok {
					r.Changes = cs
					delete(args, "input")
				} else {
					r.Raw = text
					delete(args, "input")
				}
			}
		}
	case engine.AskTrash:
		var paths []string
		take("paths", &paths)
		r.Title, r.Icon = locales.ApprovalTrash(several(paths, filepath.Base)), kit.SymDelete
		if whole {
			for _, p := range paths {
				icon := kit.SymFile
				if info, err := os.Lstat(p); err == nil && info.IsDir() {
					icon = kit.SymFolder
				}
				r.Facts = append(r.Facts, approvals.Fact{Icon: icon, Now: l.short(p)})
			}
		}
	case engine.AskFolder:
		r.Title = locales.ApprovalFolder()
		r.Suggests, r.Why = oneLine(a.Text), locales.ApprovalFolderNote()
		take("path", &path)
		r.Dir = l.short(path)
	case engine.AskNewWhale:
		var name, duty, message string
		var blank, mine bool
		take("name", &name)
		take("message", &message) // 同意以后交给它开工
		take("duty", &duty)       // 卡片上那一格
		take("blank", &blank)
		take("by_user", &mine) // 谁写的不用说，只是不落进原文
		r.Title, r.Why, r.Goal = locales.ApprovalNewWhale(name), "", &approvals.Goal{Codename: name, Goal: duty, Blank: blank}
		if blank && name == "" {
			r.Title = locales.ApprovalGoal()
		}
	case engine.AskReached:
		args = nil
		if g := a.Reached; g != nil {
			r.Title, r.Why = locales.ReachedTitle(oneLine(g.Goal)), ""
			r.Reached = &approvals.Reached{Goal: oneLine(g.Goal), Summary: g.Summary, Outside: g.Outside}
			for _, p := range g.Proofs {
				what := p.What
				if p.Kind == "task" && what == "" {
					what = locales.ReachedTask(strconv.FormatInt(p.Task, 10))
				}
				why := ""
				if !p.Verified {
					why = say(unproven, p.Reason, locales.ProblemUnknown)
				}
				r.Reached.Proofs = append(r.Reached.Proofs, approvals.Proof{What: oneLine(what), Why: why, Passed: p.Verified})
			}
		}
	case engine.AskStuck, engine.AskMissed:
		args = nil
		if g := a.Stuck; g != nil {
			r.Title, r.Why = locales.StuckTitle(oneLine(g.What)), ""
			if g.Missed {
				r.Title = locales.MissedTitle(oneLine(g.What))
			}
			r.Stuck = &approvals.Stuck{Goal: oneLine(g.Goal), Missed: g.Missed, What: oneLine(g.What), Need: oneLine(g.Need), Outside: g.Outside}
		}
	case engine.AskWake:
		args, r.Lost, r.Icon, r.Why = nil, true, kit.Halted, locales.WakeLostWhy()
		r.Title = locales.WakeLostTitleNone()
		if l := a.Wake; l != nil && l.Title != "" {
			r.Title = locales.WakeLostTitle(oneLine(l.Title))
		}
	case engine.AskRoutine:
		args = nil
		if s := a.Routine; s != nil {
			r.Title = locales.RoutineStopped(s.Title)
			r.Stopped = &approvals.Stopped{Routine: s.ID, Name: s.Title, Since: s.Since, Times: s.Times, Why: oneLine(came(s.Last))}
		}
	default:
		if strings.HasPrefix(a.Tool, "mcp__") {
			r.Title, r.Why, outside = locales.ApprovalTool(plug(a.Tool)), "", true
			r.Trust = a.Trustable
			server, name, _ := strings.Cut(strings.TrimPrefix(a.Tool, "mcp__"), "__")
			switch {
			case a.Browser != nil:
				l.layBrowser(&r, a.Browser, name, take, whole)
			case a.Change != nil:
				l.layDiary(&r, a.Change, whole)
				if r.Loses {
					r.Title = losing(a.Loss, oneLine)
				}
				args = nil
			case a.Connector != "":
				if d, ok := diaryOf(server); ok { // 只看不改的，你让它也先问
					r.Title = locales.ApprovalConnector(d.Tool(name), d.Title())
					break
				}
				r.Title = locales.ApprovalConnector(name, a.Connector)
			}
			break
		}
		// 卡片等着你拍板，认不出的照原名写出来，才知道批的是什么。
		r.Title = locales.ApprovalTool(a.Tool)
		if do, ok := verbOf(a.Tool); ok {
			r.Title = do.Word()
		}
	}
	if !whole {
		r.Raw = ""
		return r
	}
	if missed != nil {
		r.Raw = locales.ApprovalUnreadable(missed.Error())
	}
	if !outside {
		for _, k := range harmless {
			delete(args, k)
		}
	}
	if len(args) > 0 {
		rest, err := json.MarshalIndent(args, "", "  ")
		if err != nil {
			panic(err) // 刚从 JSON 里读出来的
		}
		r.Raw = strings.TrimSpace(r.Raw + "\n" + string(rest))
	}
	return r
}

// longest 是卡片里能摊开看的文件最大多大。
const longest = 1 << 20

var errNotText = &saying{locales.ApprovalNotText}

// current 读一个文件现在的内容。没有这个文件不算错。
func current(path string) (text string, had bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, longest+1))
	if err != nil {
		return "", true, err
	}
	if len(b) > longest || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return "", true, errNotText
	}
	return string(b), true, nil
}

// heads 是补丁里每个文件开头的那几种说法。
var heads = regexp.MustCompile(`(?m)^\*\*\* (Add|Update|Delete) File: (.+)$`)

// patched 是一份补丁动到的文件。
func patched(args json.RawMessage) []string {
	var a struct{ Input string }
	if json.Unmarshal(args, &a) != nil {
		return nil
	}
	var out []string
	for _, m := range heads.FindAllStringSubmatch(a.Input, -1) {
		out = append(out, strings.TrimSpace(m[2]))
	}
	return out
}

// changes 把一份补丁拆成一个个文件的改动。有一行看不懂就整份不认，原文照登。
func (l *Live) changes(files *still, patch, home string) (out []approvals.Change, ok bool) {
	var before, after strings.Builder
	var now *approvals.Change
	end := func() {
		if now != nil {
			if !now.Removed {
				now.Before = before.String()
			}
			now.After = after.String()
			out = append(out, *now)
		}
		before.Reset()
		after.Reset()
	}
	for line := range strings.Lines(patch) {
		bareLine := strings.TrimRight(line, "\r\n")
		if m := heads.FindStringSubmatch(bareLine); m != nil {
			end()
			path := strings.TrimSpace(m[2])
			path = within(home, path)
			now = &approvals.Change{Path: l.short(path), New: m[1] == "Add", Removed: m[1] == "Delete"}
			if !now.New {
				now.File = path
			}
			if now.Removed {
				text, _, err := files.read(path)
				if err != nil {
					return nil, false
				}
				now.Before = text
			}
			continue
		}
		switch {
		case bareLine == "*** Begin Patch", bareLine == "*** End Patch", bareLine == "*** End of File", bareLine == "" && now == nil:
		case now == nil:
			return nil, false
		case strings.HasPrefix(bareLine, "*** Move to: "):
			now.Path += " → " + strings.TrimPrefix(bareLine, "*** Move to: ")
		case strings.HasPrefix(line, "@@"):
			before.WriteString(line)
			after.WriteString(line)
		case strings.HasPrefix(line, "+"):
			after.WriteString(line[1:])
		case strings.HasPrefix(line, "-"):
			before.WriteString(line[1:])
		case strings.HasPrefix(line, " "):
			before.WriteString(line[1:])
			after.WriteString(line[1:])
		case bareLine == "":
			before.WriteString(line)
			after.WriteString(line)
		default:
			return nil, false
		}
	}
	end()
	return out, len(out) > 0
}

// within 是一条路径的完整写法，相对的从 dir 算起。
func within(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// dirOf 是鲸鱼的工作目录。它说的每一步都从那里算起，后台任务里的也是。
func (l *Live) dirOf(whaleID int64) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, w := range l.all {
		if w.ID == whaleID {
			return w.Dir
		}
	}
	return ""
}

func (l *Live) place(dir, home string, taskID int64) string {
	switch dir {
	case home:
		return locales.ApprovalOwnFolder()
	case filepath.Join(home, "tasks", strconv.FormatInt(taskID, 10)):
		return locales.ApprovalTaskFolder()
	}
	return l.short(dir)
}

// short 把用户文件夹写成 ~。
func (l *Live) short(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}

func question(a engine.Ask) *approvals.Question {
	q := &approvals.Question{ID: a.ID, Whale: a.WhaleID, Ask: a.Text, Multi: a.Multi, Later: a.Later, At: a.At}
	for _, c := range a.Choices {
		q.Options = append(q.Options, approvals.Option{Title: c.Label, Detail: c.Detail, Suggested: c.Suggested})
	}
	switch { // 这两样的选项是代号，也只能从里面选
	case a.Pointer:
		q.Ask, q.Closed = pointerAsk(a.App), true
		if a.Text != "" {
			q.Notes = append(q.Notes, locales.ComputerMouseSays(a.Text))
		}
		q.Notes = append(q.Notes, locales.ComputerMouseWarn())
		for i, c := range a.Choices {
			q.Options[i] = appChoice(c.Label)
			if c.Label == engine.AppOnce {
				q.Options[i] = approvals.Option{Title: locales.ComputerMouseYes(), Detail: locales.ComputerMouseYesMore()}
			}
		}
	case a.App != "":
		q.Ask, q.Closed = locales.ComputerAsk(a.App), true
		for i, c := range a.Choices {
			q.Options[i] = appChoice(c.Label)
		}
	}
	if u := a.Unsure; u != nil { // 支线先问了鲸鱼，它也说不上
		if u.Known != "" {
			q.Notes = append(q.Notes, locales.QuestionWhaleUnsure(u.Whale, u.Known))
		} else {
			q.Notes = append(q.Notes, locales.QuestionWhaleUnsureBare(u.Whale))
		}
	}
	switch a.Status {
	case approval.Pending:
	case approval.Allowed:
		q.Picked, q.Reply = answered(a)
	default:
		q.Lapsed = true
	}
	return q
}

// pointerAsk 是它要用你的鼠标和键盘。说不上在哪个应用里，app 就是空的。
func pointerAsk(app string) string {
	if app == "" {
		return locales.ComputerMouseAskAny()
	}
	return locales.ComputerMouseAsk(app)
}

// appChoice 是能不能操作一个应用的一种回答。
func appChoice(code string) approvals.Option {
	switch code {
	case engine.AppOnce:
		return approvals.Option{Title: locales.ComputerOnce(), Detail: locales.ComputerOnceMore()}
	case engine.AppAlways:
		return approvals.Option{Title: locales.ComputerAlways(), Detail: locales.ComputerAlwaysMore()}
	case engine.AppDeny:
		return approvals.Option{Title: locales.ComputerDeny()}
	}
	return approvals.Option{Title: locales.ProblemUnknown(code)}
}

// answered 认出答的里面哪几个是选的，剩下的是自己写的。
func answered(a engine.Ask) (picked []int, own string) {
	for _, one := range a.Answers {
		i := slices.IndexFunc(a.Choices, func(c engine.Choice) bool { return c.Label == one })
		if i < 0 || slices.Contains(picked, i) {
			own = kit.List(own, one)
			continue
		}
		picked = append(picked, i)
	}
	return picked, own
}

// 「需要你的」。

type tray struct{ l *Live }

func (t tray) Items() []pending.Item {
	t.l.mu.Lock()
	defer t.l.mu.Unlock()
	return slices.Clone(t.l.items)
}

func (t tray) Watch(fn func()) (stop func()) { return t.l.trayW.watch(fn) }

func (l *Live) readTray() error {
	asks, err := l.eng.Waiting(l.ctx)
	if err != nil {
		return reading(locales.ReadInbox, err)
	}
	items := make([]pending.Item, 0, len(asks))
	waiting := make(map[int64]engine.Ask, len(asks))
	for _, a := range asks {
		waiting[a.ID] = a
		if !a.Later.IsZero() { // 推迟了的在对话里还能定，这里先不提
			continue
		}
		it := pending.Item{ID: a.ID, Whale: a.WhaleID, Entry: a.MessageID, In: a.TaskID, At: a.At}
		if a.TaskID != 0 && a.Tool != engine.AskFolder && a.Tool != engine.AskNewWhale { // 这两样总是问在主对话里
			if it.Entry, err = l.cardOf(a.TaskID); err != nil {
				return reading(locales.ReadInbox, err)
			}
		}
		if a.Kind == approval.KindApproval {
			it.Request = l.request(a)
		} else {
			it.Question = question(a)
		}
		items = append(items, it)
	}
	halted, err := l.eng.Halted(l.ctx)
	if err != nil {
		return reading(locales.ReadInbox, err)
	}
	for _, k := range halted {
		if !k.Later.IsZero() { // 推迟了的在对话里还能定，这里先不提
			continue
		}
		t := l.task(k)
		items = append(items, pending.Item{Whale: k.WhaleID, Entry: k.CardID, In: k.ID, At: k.UpdatedAt, Task: &t})
	}
	slices.SortStableFunc(items, func(a, b pending.Item) int { return a.At.Compare(b.At) })
	maps.DeleteFunc(l.asks, func(id int64, _ *laid) bool { _, ok := waiting[id]; return !ok })
	maps.DeleteFunc(l.stills, func(id int64, _ *still) bool { _, ok := waiting[id]; return !ok })
	l.mu.Lock()
	l.waiting = waiting
	l.mu.Unlock()
	if swap(&l.mu, &l.items, items) {
		l.trayW.tell()
	}
	return nil
}

// 小鲸对话底下的卡片。

type digest struct{ l *Live }

func (d digest) Cards() []pending.Card {
	d.l.mu.Lock()
	defer d.l.mu.Unlock()
	return slices.Clone(d.l.digest)
}

func (d digest) Watch(fn func()) (stop func()) { return d.l.digestW.watch(fn) }

func (l *Live) readDigest() error {
	all, err := l.eng.Digest(l.ctx)
	if err != nil {
		return reading(locales.ReadInbox, err)
	}
	out := make([]pending.Card, len(all))
	for i, c := range all {
		out[i] = pending.Card{Whale: c.WhaleID, Name: c.Name, Waits: things(c.Waits, true), Done: things(c.Done, false), Stuck: things(c.Stuck, false)}
	}
	if swap(&l.mu, &l.digest, out) {
		l.digestW.tell()
	}
	return nil
}

// things 是卡片上的几件。要你批准、回答的认它的号，等你定的支线认那条支线，有结果了的支线不是要你定的。
func things(all []engine.DigestItem, waits bool) []pending.Thing {
	out := make([]pending.Thing, len(all))
	for i, it := range all {
		t := pending.Thing{Task: it.Task, Entry: it.Message, Title: it.Title, At: it.At}
		switch {
		case it.Ask != 0:
			t.Key = pending.Key{Ask: it.Ask}
		case waits:
			t.Key = pending.Key{Task: it.Task}
		}
		out[i] = t
	}
	return out
}
