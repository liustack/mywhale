package live

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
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

func (d desk) Deny(id int64) error {
	return d.l.using(func() error { return d.l.eng.Deny(d.l.ctx, id) })
}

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
	approval.Pending: approvals.Pending, approval.Allowed: approvals.Approved, approval.Denied: approvals.Denied,
	approval.Cancelled: approvals.Lapsed, approval.Expired: approvals.Lapsed,
}

// request 是一张审批在界面上的样子。等着定的那些只在第一次见到时读一遍要改的文件，
// 之后一直是那一份：卡片上看到什么，批准的就是什么。
func (l *Live) request(a engine.Ask) *approvals.Request {
	if a.Status == approval.Pending {
		if r, ok := l.asks[a.ID]; ok {
			return r
		}
		r := l.lay(a, true)
		l.asks[a.ID] = &r
		return &r
	}
	delete(l.asks, a.ID)
	r := l.lay(a, false)
	r.Verdict = verdicts[a.Status]
	r.Again = a.Status == approval.Expired && !a.Unseen
	if a.Reapproved {
		r.Verdict, r.Again = approvals.Approved, false
	}
	return &r
}

// wider 是 dsh 写在理由前面的那一段：要放宽到哪一档。
var wider = regexp.MustCompile(`^escalate sandbox to ([a-z-]+): *`)

// harmless 是 dsh 自己的工具里不影响做什么的参数，不用亮出来：说明、限时、和理由说的同一件事。
// 外面的工具参数叫这些名字也可能有后果，不在此列。
var harmless = []string{"description", "timeoutMs", "justification", "sandbox_permissions"}

// lay 把工具和它的参数排成卡片。认得的排成命令和改动，排不下的原文照登，一样都不藏。
// whole 是要不要连文件一起读，定完的卡片只剩标题，用不着。
func (l *Live) lay(a engine.Ask, whole bool) approvals.Request {
	r := approvals.Request{ID: a.ID, Whale: a.WhaleID, Why: a.Text, Verdict: approvals.Pending, At: a.At, Opaque: a.Unseen}
	if m := wider.FindStringSubmatch(a.Text); m != nil {
		r.Why = strings.TrimSpace(a.Text[len(m[0]):])
		if m[1] == "danger-full-access" {
			r.Why = strings.TrimSpace(r.Why + "\n批准以后，这一步不受文件夹限制。")
		}
	}
	if a.Note != "" {
		r.Why = strings.TrimSpace(r.Why + "\n" + a.Note)
	}
	home := l.homeOf(a)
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
	var path string
	abs := func() string {
		if filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(home, path)
	}
	var missed error // 要改的文件现在读不了
	outside := false
	switch a.Tool {
	case "bash":
		r.Title = "运行一条命令"
		var cmd, dir string
		if take("command", &cmd) {
			r.Commands = []string{cmd}
		}
		take("workdir", &dir)
		if dir != "" && !filepath.IsAbs(dir) {
			dir = filepath.Join(home, dir)
		}
		r.Dir = l.place(cmp.Or(dir, home), home)
	case "write":
		take("file_path", &path)
		r.Title = "写 " + filepath.Base(path)
		c := approvals.Change{Path: l.short(abs())}
		if take("content", &c.After) && whole {
			var had bool
			c.Before, had, missed = current(abs())
			c.New = !had && missed == nil
			r.Changes = []approvals.Change{c}
		}
	case "edit":
		take("file_path", &path)
		r.Title = "改 " + filepath.Base(path)
		var from, to string
		var all bool
		if _, ok := args["old_string"]; ok && args["new_string"] != nil && take("old_string", &from) && take("new_string", &to) {
			take("replace_all", &all)
			if whole {
				c := approvals.Change{Path: l.short(abs()), Before: from, After: to}
				// 整个文件都在手上就给整份的前后，看得出改在哪。对不上就只给这一段。
				if now, had, err := current(abs()); err == nil && had && from != "" {
					switch n := strings.Count(now, from); {
					case all && n > 0:
						c.Before, c.After = now, strings.ReplaceAll(now, from, to)
					case n == 1:
						c.Before, c.After = now, strings.Replace(now, from, to, 1)
					}
				}
				r.Changes = []approvals.Change{c}
			}
		}
	case "apply_patch":
		files := patched(a.Args)
		r.Title = fmt.Sprintf("改 %d 个文件", len(files))
		if len(files) == 1 {
			r.Title = "改 " + filepath.Base(files[0])
		}
		if whole {
			var text string
			if json.Unmarshal(args["input"], &text) == nil {
				if cs, ok := l.changes(text, home); ok {
					r.Changes = cs
					delete(args, "input")
				} else {
					r.Raw = text
					delete(args, "input")
				}
			}
		}
	case engine.AskFolder:
		r.Title = "改一个文件夹里的东西"
		take("path", &path)
		r.Dir = l.short(path)
	case engine.AskNewWhale:
		var name, duty string
		take("name", &name)
		take("duty", &duty) // 就是理由那一段
		r.Title = "新建一头鲸鱼：" + name
	case engine.AskSkill:
		l.laySkill(&r, a, whole)
		args = nil
	default:
		if strings.HasPrefix(a.Tool, "mcp__") {
			r.Title, r.Why, outside = a.Text, "", true // 引擎写好了是哪个连接器的哪个工具
			if name, ok := strings.CutPrefix(a.Tool, "mcp__browser__"); ok {
				if title := connectors.BrowserTool(name); title != name {
					r.Title = "在浏览器里" + title
				}
			}
			break
		}
		_, name := deedOf(a.Tool, "", nil)
		r.Title = "用 " + cmp.Or(name, a.Tool)
	}
	if !whole {
		r.Raw = ""
		return r
	}
	if missed != nil {
		r.Raw = "读不了它现在的内容，下面只有要写进去的：" + missed.Error()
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

var errNotText = errors.New("不是文字，或者太大")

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
func (l *Live) changes(patch, home string) (out []approvals.Change, ok bool) {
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
			if !filepath.IsAbs(path) {
				path = filepath.Join(home, path)
			}
			now = &approvals.Change{Path: l.short(path), New: m[1] == "Add", Removed: m[1] == "Delete"}
			if now.Removed {
				text, _, err := current(path)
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

// homeOf 是问你的那一步在哪个文件夹里跑，相对的路径从那里算起。长活有自己的一个。
func (l *Live) homeOf(a engine.Ask) string {
	home := l.dirOf(a.WhaleID)
	if a.TaskID != 0 {
		return filepath.Join(home, "tasks", strconv.FormatInt(a.TaskID, 10))
	}
	return home
}

func (l *Live) place(dir, home string) string {
	if dir == home {
		if filepath.Base(filepath.Dir(home)) == "tasks" {
			return "这件长活的文件夹"
		}
		return "它自己的文件夹"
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
	q := &approvals.Question{ID: a.ID, Whale: a.WhaleID, Ask: a.Text, Multi: a.Multi, At: a.At}
	for _, c := range a.Choices {
		q.Options = append(q.Options, approvals.Option{Title: c.Label, Detail: c.Detail})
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

// answered 从存下来的一句话认出选了哪几个，剩下的是自己写的。能选好几个时，引擎用顿号连着存。
func answered(a engine.Ask) (picked []int, own string) {
	own = a.Answer
	for i, c := range a.Choices {
		if own == c.Label {
			return append(picked, i), ""
		}
		if rest, ok := strings.CutPrefix(own, c.Label+"、"); ok && a.Multi {
			picked, own = append(picked, i), rest
		}
	}
	return picked, own
}

// 等你处理。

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
		return reading("等你处理的事", err)
	}
	items := make([]pending.Item, 0, len(asks))
	waiting := make(map[int64]engine.Ask, len(asks))
	for _, a := range asks {
		it := pending.Item{ID: a.ID, Whale: a.WhaleID, Entry: a.MessageID, In: a.TaskID, Thread: a.ThreadID, At: a.At}
		if a.TaskID != 0 && a.Tool != engine.AskFolder && a.Tool != engine.AskNewWhale { // 这两样总是问在主对话里
			if it.Entry, err = l.cardOf(a.TaskID); err != nil {
				return reading("等你处理的事", err)
			}
		}
		if a.Kind == approval.KindApproval {
			it.Request = l.request(a)
		} else {
			it.Question = question(a)
		}
		items = append(items, it)
		waiting[a.ID] = a
	}
	maps.DeleteFunc(l.asks, func(id int64, _ *approvals.Request) bool { _, ok := waiting[id]; return !ok })
	l.mu.Lock()
	l.waiting = waiting
	l.mu.Unlock()
	if swap(&l.mu, &l.items, items) {
		l.trayW.tell()
	}
	return nil
}
