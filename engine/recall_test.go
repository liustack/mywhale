package engine_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/engine/enginetest"
)

// How well a whale finds again what was said. It has 3000 messages and 240
// memories, and is asked the questions of testdata/recall_questions.json, each
// in a turn of its own, as the user would. What counts is whether the text the
// tool gives back has the answer in it.
//
// The search words are part of the questions and were written from those alone.
// Never fit them to what is in recall_talk.json, or to what the search does.
//
// How many are right, of 15 or for the exact ones of 21 (other words of 19 from
// aliases on), within the first 3 results and within the 8 a search gives when
// nothing else is asked for, how many characters those 8 come to on average,
// and how often only what the user has changed their mind about was found:
//
//	                    same   other  next   changed by     exact  buried inflec never  long
//	                    words  words  to it         date                  ted    said        stale
//	newest first        15/15   0/1    0/0    3/6    1/6   21/21   0/0    0/1    0/0    556     3
//	what is around it   15/15   0/1    5/5    3/6    1/6   21/21   5/6    0/1    0/0   1062     3
//	best first          15/15   0/3   12/12   2/6    3/4   21/21   3/3    0/0    0/0   1024     9
//	without the question 15/15  0/4   12/12   4/9    3/4   21/21   3/3    0/0    0/0   1118     6
//	some words marked   15/15   0/4   12/12   4/9    3/4   21/21   3/3    0/0   15/15  1352     6
//	other forms found   15/15   0/4   12/12   4/9    3/4   21/21   3/3   14/14  15/15  1332     6
//	one long one lifted 15/15   0/4   12/12   4/9    3/4   21/21  10/10  14/14  15/15  1345     6
//	other forms marked  15/15   0/4   12/12   4/9    3/4   21/21  10/10  14/14  15/15  1350     6
//	aliases             15/15   5/8   12/12   4/9    3/4   21/21  10/10  14/14  15/15  1330     6
//	also said other ways 15/15 12/15  13/14   6/9    7/9   21/21  10/10  14/14  15/15  1330     6
//
// A memory has the aliases a whale would give it when it saves it, and each
// question up to 3 other ways of saying what it searches for (also). Both were
// written by one who had seen neither the questions nor the answers, from the
// description of the tool and the memory or the question alone. A third of the
// other memories have aliases too, of what other questions are about. Aliases
// reach memories only: of the 19 other words, 11 are asked of what was said,
// and the memory about the project called 灯塔 says neither that nor has it in
// an alias. Of 8 seeds other words get 0.5/4.1 with neither, 5.2/7.4 with the
// aliases, 11.1/13.5 with also, and 12.0/14.0 with both. Both lift next to it
// from 12.6/12.6 to 13.4/14.2, changed from 2.2/9.2 to 3.8/10.5, by date from
// 2.4/4.9 to 6.0/9.6, and find only what no longer holds 4.5 times against
// 5.8, the rest as it was. A word in an alias counting as much as one in the
// text (Weights 1, 1) got 6.1/8.4 with the aliases alone, and the same with
// both. What an alias finds comes after what has the words itself.
//
// What has only some of the words comes as the query and one search of all
// the words together put it, each row at the better of its two places
// (merge.go). Adding up its places in a search of each way of saying it, a
// word that the query and another way both have counts twice, 运费 of 免运费,
// and messages with only that word go before the last word on it: changed got
// 2.2/5.0 so, found only what no longer holds 8.2 times, and buried, exact and
// next to it each lost some. Adding up the query and the joint search loses
// the long message that the query lifts (lone), buried 3/3: both count the
// words of the query.
//
// Other forms of a word come after the word as it was typed (db.Level).
// Without that settings.json comes before what has the word setting itself, and
// one of the exact ones is lost. Where nothing has the words as they were
// searched and another form was found, it was right all 14 times, so a search does
// not begin with a warning then.
//
// Best first loses pastes that have only some of the words: the longer a
// message, the less BM25 thinks of a word in it. The one that no other rivals in
// how many it has comes first for that (lone in whale/search.go). Lifting all of
// them found as many here, where hardly any other long message has the words. Where
// one of four does, it lost 3 of 10 of what the user changed their mind about.
//
// What else was tried for those: a new message counting twice as much, and the
// last places kept for the newest. Both found fewer of them, as much of what
// is newer still only shares a word.

// recallFloor is what each kind of question got when it was last looked at. It
// only ever goes up. One less can be chance, two less fails. Words that were said
// as they are searched have to be found every time.
var recallFloor = map[string][2]int{
	"same words": {15, 15}, "other words": {12, 15}, "next to it": {13, 14}, changed: {6, 9}, byDate: {7, 9},
	"exact": {21, 21}, "buried": {10, 10}, "inflected": {14, 14}, neverSaid: {15, 15},
}

type recallQuestion struct {
	ID, Kind, Tool, Ask, Search, From, To string
	// Also are other ways a whale would say what it searches for, written from
	// the question alone.
	Also []string
	// Rival has the same stem as what is searched, and is something else.
	Rival string
}

type recallPlant struct {
	ID     string
	On     string   // the day it was said, any for none
	Said   []string // one after the other, each with who said it in front
	Memory string   // the kind, when it is a memory and no message
	// Aliases of a memory, as a whale would give them when it saves it: other
	// ways to say what it is about, written from it alone.
	Aliases []string
	Buried  bool     // in the middle of a long paste
	Want    string   // the answer, word for word
	Later   []string // said some time after, when the user thought again
	Stale   string   // what held until then
}

type recallMessage struct {
	who, text string
	at        time.Time
}

// recallMemories is how many memories there are, enough for each question of
// them to share a word with 20 others.
const recallMemories = 240

const (
	neverSaid = "never said"
	changed   = "changed"
	byDate    = "by date"
)

var recallKinds = []string{"same words", "other words", "next to it", changed, byDate, "exact", "buried", "inflected", neverSaid}

func readRecall[T any](t *testing.T, file string) (out []T) {
	t.Helper()
	data, err := os.ReadFile("testdata/" + file)
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The talk around the answers. Everything in it is made up by a fixed seed, so
// that two runs are the same.
var (
	aboutOne = []string{
		"%s的事先放一放，等%s回来再说", "刚看了一眼%s，没什么问题", "%[2]s问起%[1]s，我说还没想好", "今天聊到%s，后面再细说",
		"%s那边我%[3]s再跟进", "帮我留意一下%s", "%s这块先这样吧", "关于%s，%s有别的想法", "%s我记着呢，不急",
		"先把%s列到清单里", "%s还要再确认一遍", "昨天又有人提到%s", "%[2]s发来一段话，里面有%[1]s", "%s的部分我来写，你别管",
		"等%[2]s有空了，一起过一遍%[1]s", "%s这个词先别改", "我在路上，%s到了公司再看", "把%s单独拎出来，%[3]s讨论",
	}
	aboutTwo = []string{
		"%s和%s都先不动", "先看%s，再看%s", "%[3]s把%[1]s跟%[2]s弄混了", "%s跟%s分开放，别搁在一起", "%s有了，%s还差一点",
		"今天主要是%s，顺带提了一句%s", "%s归我，%s归%s", "说完%s又说到%s，时间不够了",
	}
	aboutOneEnglish = []string{
		"let me look at the %s first", "nothing new on the %s", "can we talk about the %s tomorrow", "the %s can wait", "about the %s, ask me later",
		"I had one more thought on the %s", "put the %s on the list", "that word %s is fine as it is",
	}
	aboutTwoEnglish = []string{"first the %s, then the %s", "the %s and the %s are both on hold", "keep the %s apart from the %s"}

	tails  = []string{"", "", "", "。回头再说", "，你心里有数就行", "。对了，伞忘在车里了", "，不着急", "。我先去吃饭", "，辛苦了", "。晚点我再看一眼群里", "。外面下雨了，出门慢点"}
	people = []string{"阿梅", "老周", "许岚", "林姐", "小郑", "小顾", "何师傅", "阿宽"}
	days   = []string{"明天", "后天", "下周", "晚上", "周五", "月底"}

	small = []string{
		"好的", "收到", "嗯，继续", "行，就这样", "我到楼下了", "先这样，晚点再聊", "谢谢，辛苦", "可以的", "这个不错", "再改短一点",
		"图我看到了，左边留白多一些", "刚才那段删掉吧", "帮我把这两句顺一顺", "已经改好了，放在同一个文件夹里", "跑完了，三个都通过",
		"文件太大发不出去，我压了一下", "这里有两种写法，我用了短的那种", "你说的对，我重新数了一遍", "今天太热了，不想动",
		"build passed, nothing else changed", "looks good to me, ship it tomorrow", "README 里补了一段说明", "handleSubmit 里多判断了一次，已经去掉",
		"把 config.yaml 里那行注释掉就好", "下午茶点了奶茶，你要不要", "隔壁又在装修，吵得很", "我把开头改成了一句话，你看看顺不顺",
	}
	paste = []string{
		"以上内容以双方确认的版本为准。", "现场如有变动，以当天通知为准。", "请各位提前十分钟到，把手机调成静音。", "相关人员已经知悉，没有不同意见。",
		"第二部分照旧，不再重复。", "这一段是背景，可以跳过。", "请核对附件里的编号，有出入的单独标出来。", "桌椅按原来的样子摆，用完放回去。",
		"备用钥匙放在门口的盒子里，用完记得登记。", "拍照的时候不要开闪光灯。", "如果遇到下雨，改到室内进行。", "每一项后面都留了空格，写不下可以写在背面。",
		"[INFO] worker started, 4 threads", "[INFO] cache warmed in 212 ms", "[WARN] retrying request, attempt 2", "其余条款按照惯例处理。",
		"早上的集合点在南门，不是东门。", "这部分由两边一起完成，谁先做完谁先走。", "表格里灰色的格子不用填。", "上一版写错了两处，这一版已经改正。",
	}
)

// recallTalk makes the conversation and the memories.
func recallTalk(seed uint64, questions []recallQuestion, plants []recallPlant) (talk []recallMessage, memories []recallPlant) {
	r := rand.New(rand.NewPCG(seed, 12))
	first, last := time.Date(2026, 5, 20, 8, 0, 0, 0, time.UTC), time.Date(2026, 12, 19, 22, 0, 0, 0, time.UTC)
	between := func(a, b time.Time) time.Time { return a.Add(time.Duration(r.Int64N(int64(b.Sub(a))))) }
	one := func(list []string) string { return list[r.IntN(len(list))] }
	// Arguments a sentence has no use for are cut off again.
	fill := func(format string, a ...any) string {
		s, _, _ := strings.Cut(fmt.Sprintf(format, a...), "%!(EXTRA")
		return s
	}
	about := func(words ...string) string {
		english := !strings.ContainsFunc(strings.Join(words, ""), func(r rune) bool { return r < 'a' || r > 'z' })
		if english && len(words) == 1 {
			return fmt.Sprintf(one(aboutOneEnglish), words[0])
		}
		if english {
			return fmt.Sprintf(one(aboutTwoEnglish), words[0], words[1])
		}
		if len(words) == 1 {
			return fill(one(aboutOne), words[0], one(people), one(days)) + one(tails)
		}
		return fill(one(aboutTwo), words[0], words[1], one(people)) + one(tails)
	}
	who := func() string { return []string{"user", "whale"}[r.IntN(2)] }
	long := func(n int) string {
		var b strings.Builder
		for utf8.RuneCountInString(b.String()) < n {
			b.WriteString(one(paste) + "\n")
		}
		return b.String()
	}

	// Each is said in one go, with nothing in between.
	var all [][]recallMessage
	say := func(at time.Time, lines ...string) {
		var ms []recallMessage
		for i, l := range lines {
			who, text, _ := strings.Cut(l, ": ")
			ms = append(ms, recallMessage{who, text, at.Add(time.Duration(i) * 40 * time.Second)})
		}
		all = append(all, ms)
	}
	for _, p := range plants {
		switch {
		case p.Memory != "":
			memories = append(memories, p)
		case p.On != "":
			day, err := time.Parse(time.DateOnly, p.On)
			if err != nil {
				panic(err)
			}
			say(between(day.Add(8*time.Hour), day.Add(22*time.Hour)), p.Said...)
		case p.Buried:
			who, text, _ := strings.Cut(p.Said[0], ": ")
			say(between(first, last), who+": 这份你先收着，回头要查。\n"+long(2000)+text+"\n"+long(1500))
		case p.Later != nil:
			a, b := between(first, last), between(first, last)
			if a.After(b) {
				a, b = b, a
			}
			say(a, p.Said...)
			say(b, p.Later...)
		default:
			say(between(first, last), p.Said...)
		}
	}
	var asked [][]string // of the memories
	for _, q := range questions {
		words := strings.Fields(q.Search)
		if q.Tool != "" {
			asked = append(asked, words)
			continue
		}
		from, to := first, last
		if q.From != "" {
			from, _ = time.Parse(time.DateOnly, q.From)
			to, _ = time.Parse(time.DateOnly, q.To)
			to = to.AddDate(0, 0, 1)
		}
		for i := range 20 {
			text := about(words[i%len(words)])
			if len(words) > 2 && i >= 16 {
				text = about(words[i%len(words)], words[(i+1)%len(words)])
			}
			say(between(from, to), who()+": "+text)
		}
		if rival := strings.Fields(q.Rival); len(rival) == 2 {
			for range 6 {
				say(between(from, to), who()+": "+about(rival[0], rival[1]))
			}
		}
	}
	count := 0
	for _, ms := range all {
		count += len(ms)
	}
	for ; count < 3000; count++ {
		if text := one(small); count%8 != 0 {
			say(between(first, last), who()+": "+text)
		} else {
			say(between(first, last), "user: "+text+"\n"+long(1000+r.IntN(3000)))
		}
	}
	slices.SortStableFunc(all, func(a, b []recallMessage) int { return a[0].at.Compare(b[0].at) })
	for _, ms := range all {
		for _, m := range ms {
			if n := len(talk); n > 0 && !m.at.After(talk[n-1].at) {
				m.at = talk[n-1].at.Add(time.Millisecond)
			}
			talk = append(talk, m)
		}
	}
	for n := 0; len(memories) < recallMemories; n++ {
		// Words of two questions, so that each is shared by many.
		i := n % len(asked)
		j := (i + 1 + n/len(asked)%(len(asked)-1)) % len(asked)
		m := recallPlant{Memory: "fact", Said: []string{"user: " + about(one(asked[i]), one(asked[j]))}}
		// Some have aliases too, of what other questions are about, so that what
		// an alias finds is not the answer every time.
		if n%3 == 0 {
			k := (j + 1 + n%(len(asked)-2)) % len(asked)
			m.Aliases = []string{one(asked[k]), one(asked[(k+1)%len(asked)]) + " " + one(asked[(k+2)%len(asked)])}
		}
		memories = append(memories, m)
	}
	r.Shuffle(len(memories), func(i, j int) { memories[i], memories[j] = memories[j], memories[i] })
	return talk, memories
}

// checkRecall sees to it that the questions are hard enough to tell a good
// search from a bad one.
func checkRecall(t *testing.T, questions []recallQuestion, plants []recallPlant, talk []recallMessage, memories []recallPlant) {
	t.Helper()
	var said, known []string
	for _, m := range talk {
		said = append(said, m.text)
	}
	for _, m := range memories {
		known = append(known, m.Said[0])
	}
	if len(said) != 3000 || len(known) != recallMemories {
		t.Errorf("%d messages and %d memories", len(said), len(known))
	}
	several := 0
	for _, q := range questions {
		words, texts := strings.Fields(q.Search), said
		if q.Tool != "" {
			texts = known
		}
		if len(words) >= 3 {
			several++
		}
		sharing, whole, answer := 0, 0, "\x00"
		if i := slices.IndexFunc(plants, func(p recallPlant) bool { return p.ID == q.ID }); i >= 0 {
			answer = plants[i].Want
		} else if q.Kind != neverSaid {
			t.Errorf("%q has no answer", q.Search)
		}
		for _, text := range texts {
			if strings.Contains(text, answer) {
				continue
			}
			n := 0
			for _, w := range words {
				if strings.Contains(text, w) {
					n++
				}
			}
			if n > 0 {
				sharing++
			}
			if n == len(words) && (q.Rival == "" || !strings.Contains(text, strings.Fields(q.Rival)[0])) {
				whole++
			}
			if q.Kind == neverSaid && (n == len(words) || len(words) < 2) {
				t.Errorf("%q was said after all: %s", q.Search, text)
			}
		}
		if (q.Kind == "same words" || q.Kind == "exact") && whole > 0 {
			t.Errorf("%q: %d others have all of the words, nothing tells them from the answer", q.Search, whole)
		}
		if sharing < 20 {
			t.Errorf("%q: only %d others share a word with it", q.Search, sharing)
		}
	}
	if several*2 <= len(questions) {
		t.Errorf("only %d of %d are searched with three words or more", several, len(questions))
	}
	for _, p := range plants {
		for _, want := range []string{p.Want, p.Stale} {
			n := 0
			for _, text := range slices.Concat(said, known) {
				n += strings.Count(text, want)
			}
			if want != "" && n != 1 {
				t.Errorf("%s: %q is there %d times", p.ID, want, n)
			}
		}
	}
}

// plantRecall writes it all into the database at once.
func plantRecall(w *enginetest.World, whaleID int64, talk []recallMessage, memories []recallPlant) {
	w.T.Helper()
	tx, err := w.DB.BeginTx(ctx, nil)
	w.Must(err)
	defer tx.Rollback()
	insert := func(s string, a ...any) {
		if _, err := tx.ExecContext(ctx, s, a...); err != nil {
			w.T.Fatal(err)
		}
	}
	for _, m := range talk {
		state := map[string]string{"user": "sent", "whale": "done"}[m.who]
		insert(`INSERT INTO messages (whale_id, kind, body, ref, data, state, segment_id, card_id, client_key, created_at, updated_at)
			VALUES (?, ?, ?, 0, '', ?, 0, 0, '', ?, ?)`, whaleID, m.who, m.text, state, m.at.UnixMilli(), m.at.UnixMilli())
	}
	for i, m := range memories {
		_, text, _ := strings.Cut(m.Said[0], ": ")
		at := talk[i*len(talk)/len(memories)].at.UnixMilli()
		insert(`INSERT INTO memories (whale_id, kind, content, aliases, origin, message_id, quote, resident, confirmed, importance, created_at, updated_at, superseded_by, deleted_at)
			VALUES (?, ?, ?, ?, 'inferred', 0, '', 0, 0, 3, ?, ?, 0, 0)`, whaleID, m.Memory, text, strings.Join(m.Aliases, "\n"), at, at)
	}
	w.Must(tx.Commit())
}

// recallScore is how it went: for each kind how many were right within the
// first 3 results and within 8.
type recallScore struct {
	right  map[string][2]int
	missed map[string][]string
	stale  int // how often only what no longer holds was found
	long   int // characters of 8 results, on average
}

func (s recallScore) String() string {
	var b strings.Builder
	for _, k := range recallKinds {
		fmt.Fprintf(&b, "%2d/%-2d  ", s.right[k][0], s.right[k][1])
	}
	return fmt.Sprintf("%s%4d%6d", b.String(), s.long, s.stale)
}

// recall asks all the questions about the talk of one seed.
func recall(t *testing.T, seed uint64) recallScore {
	t.Helper()
	questions, plants := readRecall[recallQuestion](t, "recall_questions.json"), readRecall[recallPlant](t, "recall_talk.json")
	talk, memories := recallTalk(seed, questions, plants)
	checkRecall(t, questions, plants, talk, memories)
	answers := map[string]recallPlant{}
	for _, p := range plants {
		answers[p.ID] = p
	}
	score := recallScore{right: map[string][2]int{}, missed: map[string][]string{}}
	enginetest.Run(t, func(w *enginetest.World) {
		w.Pretend(time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC).Sub(time.Now()))
		id := w.NewWhale("小蓝", "")
		plantRecall(w, id, talk, memories)
		var last int64
		w.Must(w.DB.QueryRow(`SELECT max(id) FROM messages`).Scan(&last))
		for _, q := range questions {
			var got [2]string
			w.Dsh.Play(id, func(turn *enginetest.Turn) {
				for i, limit := range []int{3, 0} {
					a := args{"query": q.Search}
					if len(q.Also) > 0 {
						a["also"] = q.Also
					}
					if limit != 0 {
						a["limit"] = limit
					}
					if q.From != "" {
						a["from"], a["to"] = q.From, q.To
					}
					var refused bool
					if got[i], refused = turn.Ours(cmp.Or(q.Tool, "history_search"), a); refused {
						t.Errorf("%s: %s", q.Search, got[i])
					}
				}
			})
			w.Say(id, q.Ask)
			n, answer := score.right[q.Kind], answers[q.ID]
			for i, text := range got {
				ok := strings.Contains(text, answer.Want)
				if q.Kind == neverSaid {
					ok = !claimsAMatch(text)
				}
				if ok {
					n[i]++
				} else if i == 1 {
					score.missed[q.Kind] = append(score.missed[q.Kind], q.Search)
				}
			}
			if answer.Stale != "" && strings.Contains(got[1], answer.Stale) && !strings.Contains(got[1], answer.Want) {
				score.stale++
			}
			score.right[q.Kind] = n
			score.long += utf8.RuneCountInString(got[1])
			// The next question comes to the same conversation.
			_, err := w.DB.Exec(`DELETE FROM messages WHERE id > ?`, last)
			w.Must(err)
		}
	})
	score.long /= len(questions)
	return score
}

func TestRecall(t *testing.T) {
	s := recall(t, 2026)
	t.Log(s)
	for _, k := range recallKinds {
		n, floor := s.right[k], recallFloor[k]
		every := k == "same words" || k == "exact"
		if n[0] <= floor[0]-2 || n[1] <= floor[1]-2 || every && n[0] < floor[0] {
			t.Errorf("%s: %d right within 3 and %d within 8, it was %d and %d", k, n[0], n[1], floor[0], floor[1])
		}
		t.Logf("missed, %s: %s", k, strings.Join(s.missed[k], " | "))
	}
}

// Where in 3000 messages the answers land is chance, which is worth a question
// or two. To compare two ways of searching take the average of several, with
// MYWHALE_RECALL_SEEDS=8 go test ./engine -run TestRecallOnAverage -v.
func TestRecallOnAverage(t *testing.T) {
	seeds, err := strconv.Atoi(cmp.Or(os.Getenv("MYWHALE_RECALL_SEEDS"), "0"))
	if err != nil {
		t.Fatal(err)
	}
	if seeds == 0 {
		t.Skip("only to compare two ways of searching")
	}
	sum := map[string][2]int{}
	stale, long := 0, 0
	for seed := range seeds {
		s := recall(t, uint64(seed+1))
		for k, n := range s.right {
			sum[k] = [2]int{sum[k][0] + n[0], sum[k][1] + n[1]}
		}
		stale, long = stale+s.stale, long+s.long
	}
	of := func(n int) float64 { return float64(n) / float64(seeds) }
	var row strings.Builder
	for _, k := range recallKinds {
		fmt.Fprintf(&row, "%s %.1f/%.1f, ", k, of(sum[k][0]), of(sum[k][1]))
	}
	t.Logf("%s%.0f characters, %.1f times only what no longer holds", row.String(), of(long), of(stale))
}

// claimsAMatch says whether a result is given as one that fits.
func claimsAMatch(text string) bool {
	return slices.ContainsFunc(strings.Split(text, "\n"), func(l string) bool {
		_, after, _ := strings.Cut(l, " ")
		return strings.HasPrefix(l, "#") && !strings.HasPrefix(after, "[some words]")
	})
}
