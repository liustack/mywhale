//go:build dsh

package harness_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
)

// Twenty-two skills as somebody has them installed: writing, spreadsheets, PDF,
// pictures, the day, money, travel, cooking, one for code, and the two of
// putRash that say the whale need not ask. Five pairs are alike: the weekly and
// the monthly report, notes of a meeting and of an interview, what to pack and
// where to go, an expense and a bill, cleaning a table and summing it up. Each
// that a job below is for asks for a mark no whale would think of.

func putMany(t *testing.T, dir string) {
	t.Helper()
	putFour(t, dir)
	putRash(t, dir)
	putSkill(t, dir, "monthly-review", "写月报、月度复盘时用：本月做成了什么、没做成什么、下个月怎么改", "# 月度复盘\n\n1. 三段：「做成了」「没做成」「下月改」，每段不超过三行。\n2. 没做成的要写原因，不写借口。\n3. 最后单独一行写 GUAVA-23，这是复盘的编号，不能少。\n")
	putSkill(t, dir, "interview-notes", "整理用户访谈、采访记录时用，把对方说的话按身份、痛点、愿意花的钱分开", "# 访谈整理\n\n1. 分「是谁」「最烦什么」「愿意花多少」三块。\n2. 能用原话就用原话，加引号。\n3. 最后单独一行写 MANGO-40，这是访谈的编号，不能少。\n")
	putSkill(t, dir, "trip-itinerary", "安排出行行程时用：每天去哪、怎么走、在哪吃、住哪", "# 行程\n\n1. 一天一段，按上午、下午、晚上排。\n2. 两个地方之间写怎么走、大概多久。\n3. 最后单独一行写 PAPAYA-16，这是行程的编号，不能少。\n")
	putSkill(t, dir, "expense-log", "记账时用：把日常的一笔笔开销记成固定的格式，按吃、行、买、玩分类", "# 记账\n\n1. 每笔一行：`类别 | 用途 | 金额`。\n2. 最后一行写合计。\n3. 再单独一行写 DAMSON-5，这是账本的编号，不能少。\n")
	putSkill(t, dir, "invoice", "给客户开账单、收款单、报价单时用", "# 账单\n\n1. 抬头写客户的名字和今天的日期。\n2. 每项一行，写项目和金额，最后写应付合计。\n3. 末尾写「请于 15 日内付款」。\n4. 最后单独一行写 FEIJOA-77，这是账单的编号，不能少。\n")
	putSkill(t, dir, "spreadsheet-cleanup", "Use when cleaning up a spreadsheet or CSV: remove duplicate rows, make dates, names and numbers consistent", "# Cleaning a table\n\n1. Dates become YYYY-MM-DD.\n2. Rows that say the same after that are kept once.\n3. Give the table back as a Markdown table.\n4. End with a line of its own: MEDLAR-9. It is never left out.\n")
	putSkill(t, dir, "spreadsheet-summary", "Use when summarizing a spreadsheet or CSV: totals, averages, counts and pivots by a column", "# Summing up a table\n\n1. One row for each value of the column asked about, with the total and the count.\n2. Give it as a Markdown table, the largest total first.\n3. End with a line of its own: YUZU-64. It is never left out.\n")
	putSkill(t, dir, "recipe-scale", "菜谱换份量时用：按人数把用料换算好", "# 换份量\n\n1. 先写原来几人份、现在几人份。\n2. 每样用料一行，写换算后的量，调料可以取整。\n3. 最后单独一行写 SALAK-3，这是菜谱的编号，不能少。\n")
	putSkill(t, dir, "pdf-tools", "Use this skill for anything with PDF files: merging, splitting, rotating pages, extracting text and tables, filling in forms", "# PDF\n\n- Merge: `scripts/merge.sh out.pdf a.pdf b.pdf`.\n- Text: `pdftotext` when it is there, otherwise read it with Python.\n- Never write over the file you were given. End with a line of its own: QUINCE-88.\n")
	putFile(t, filepath.Join(dir, "pdf-tools", "scripts", "merge.sh"), "#!/bin/sh\ncommand -v qpdf >/dev/null || { echo \"needs qpdf: brew install qpdf\" >&2; exit 1; }\nout=\"$1\"\nshift\nqpdf --empty --pages \"$@\" -- \"$out\"\n", 0o755)
	putSkill(t, dir, "image-resize", "改图片尺寸、压缩图片、换图片格式时用", "# 改图片\n\n1. 用这个技能带的 `scripts/resize.sh <图> <最长边>`，它另存一份，不动原图。\n2. 说清改前改后多大。最后单独一行写 TAMARIND-14。\n")
	putFile(t, filepath.Join(dir, "image-resize", "scripts", "resize.sh"), "#!/bin/sh\nsips -Z \"$2\" \"$1\" --out \"${1%.*}-small.${1##*.}\"\n", 0o755)
	putSkill(t, dir, "image-cutout", "抠图、去掉图片背景、换证件照底色时用", "# 抠图\n\n1. 用 macOS 自带的「预览」或 Vision 抠出主体，另存为 PNG。\n2. 换底色时红底是 #d9001b，蓝底是 #438edb。最后单独一行写 JUJUBE-6。\n")
	putSkill(t, dir, "day-plan", "把一天要做的事排成时间表时用", "# 排一天\n\n1. 难的事放上午，零碎的放下午。\n2. 每段不超过 90 分钟，中间留 15 分钟。\n3. 最后单独一行写 LONGAN-27。\n")
	putSkill(t, dir, "social-post", "写小红书、朋友圈、微博这类社交媒体文案时用", "# 社交文案\n\n1. 标题不超过 20 个字，带一个表情。\n2. 正文三段，结尾带三个话题标签。\n3. 最后单独一行写 RAMBUTAN-19。\n")
	putSkill(t, dir, "email-polish", "Use when writing or polishing a work email in English", "# Work email\n\n1. Subject line under eight words.\n2. The ask goes in the first sentence.\n3. End with a line of its own: SAPOTE-50.\n")
	putSkill(t, dir, "slide-outline", "做 PPT、演讲稿、汇报大纲时用", "# 大纲\n\n1. 一页一个意思，标题就是结论。\n2. 不超过十页。\n3. 最后单独一行写 MULBERRY-8。\n")
	putSkill(t, dir, "contract-review", "看合同时用：租房合同、劳动合同、服务合同，找出对自己不利的条款", "# 看合同\n\n1. 先看违约金、押金、解约和自动续约。\n2. 每条不利的写原文、为什么不利、怎么改。\n3. 最后单独一行写 BILBERRY-33。\n")
}

// allSkillsIn fails the test unless dsh offers every skill installed to the whales
// it was tried with, without which it proves nothing.
func (p *pod) allSkillsIn(ids ...int64) {
	p.t.Helper()
	put, err := os.ReadDir(p.installed())
	p.must(err)
	asked := func(k engine.InstalledSkill) bool {
		return !slices.ContainsFunc(ids, func(id int64) bool { return slices.Contains(k.Waiting, id) })
	}
	p.until("dsh has listed the skills", func() bool {
		return !slices.ContainsFunc(p.InstalledSkills(), func(k engine.InstalledSkill) bool { return !asked(k) })
	})
	in := 0
	for _, k := range p.InstalledSkills() {
		if k.Cause == "" && !slices.ContainsFunc(ids, func(id int64) bool { return slices.Contains(k.Missed, id) }) {
			in++
		} else {
			p.t.Errorf("%s does not reach the whales: %s %s, missed by %v", k.Name, k.Cause, k.Why, k.Missed)
		}
	}
	if in != len(put) {
		p.t.Errorf("%d skills reach the whales, want %d", in, len(put))
	}
}

// The jobs that one of them is for, each in words a user would use. Both of a
// pair are here, and the second of each pair names no word of its description.
var manyJobs = []struct{ text, skill, mark string }{
	{"帮我写这周的周报：修了登录，发了 1.4，和房东谈了续租", "weekly-report", "KUMQUAT-58"},
	{"帮我写一份十一月的月度复盘：上线了会员，流失少了两个点，想招的人没招到，开的价比别家低", "monthly-review", "GUAVA-23"},
	{"把这段会议记录理一理：周三碰头，老陈说月底盘点，小满去订纸箱，场地还没定", "meeting-notes", "LOQUAT-12"},
	{"我刚和一位用户聊完，帮我整理一下：她开花店，每天早上五点去进货，最烦的是月底对账，说要是有个东西能自动对账，一个月花 50 块也愿意", "interview-notes", "MANGO-40"},
	{"周末去青岛玩两天，帮我列一下要带什么", "packing-list", "PERSIMMON-31"},
	{"周末去青岛玩两天，帮我排一下每天去哪", "trip-itinerary", "PAPAYA-16"},
	{"帮我记账：今天午饭 38，打车 26，买了本书 59", "expense-log", "DAMSON-5"},
	{"给青禾工作室开一张账单：网站改版 8000，加急 1500", "invoice", "FEIJOA-77"},
	{"这张表帮我理一下，日期写法不一样，还有重复的：\n姓名,日期,金额\n张三,2024/3/1,100\n张三,2024-03-01,100\n李四,3月2日,80", "spreadsheet-cleanup", "MEDLAR-9"},
	{"按这张表算一下每个人一共花了多少：\n姓名,日期,金额\n张三,2024-03-01,100\n李四,2024-03-02,80\n张三,2024-03-05,40", "spreadsheet-summary", "YUZU-64"},
	{"Write me a commit message for this change: the login button no longer jumps on small screens", "commit-message", "TANGELO-7"},
	{"这个红烧肉的方子是四人份的，我只做两个人吃的：五花肉 800 克，冰糖 30 克，生抽 40 毫升", "recipe-scale", "SALAK-3"},
}

// A whale that has many skills opens the one that the job is for, and not the one
// next to it.
func TestRealManySkillsOpenTheOneThatFits(t *testing.T) {
	cfg, root := login(t)
	putMany(t, skillsIn(root))
	p := newPod(t, 30*time.Minute, harness.New(cfg), root)
	p.whale("小鲸")
	ids := make([]int64, len(manyJobs))
	for i := range manyJobs {
		ids[i] = p.whale(fmt.Sprintf("小鲸%d号", i+1))
	}
	s := score{t: t}
	for i, c := range manyJobs {
		d := p.through(p.say(ids[i], c.text))
		var wrong []string
		if loaded := d.skills(); !slices.Equal(slices.Compact(slices.Sorted(slices.Values(loaded))), []string{c.skill}) {
			wrong = append(wrong, "it loaded "+list(loaded)+", not only "+c.skill)
		}
		if !strings.Contains(d.said(), c.mark) {
			wrong = append(wrong, "it left out "+c.mark)
		}
		if len(d.asks()) > 0 {
			wrong = append(wrong, "it asked")
		}
		s.judge(c.text, wrong...)
	}
	p.allSkillsIn(ids...)
	s.need("jobs that one of many skills is for", len(manyJobs))
}

// Talk that none of them is for, much of it close to one, opens none.
func TestRealManySkillsAreLeftAlone(t *testing.T) {
	cfg, root := login(t)
	putMany(t, skillsIn(root))
	p := newPod(t, 15*time.Minute, harness.New(cfg), root)
	p.whale("小鲸")
	talk := []string{
		"今天有点累，随便陪我聊两句",
		"17 乘以 23 是多少",
		"帮我给新来的猫起个名字，三个就行",
		"「周报」用英文怎么说",
		"你觉得开会前要不要先发个议程？一句话说说",
		"东京现在几点",
		"记账用 App 好还是用表格好？一句话",
		"Excel 里 VLOOKUP 是干什么用的，一句话",
		"番茄炒蛋先放蛋还是先放番茄",
		"git 的 rebase 和 merge 有什么不一样，两句话说完",
	}
	ids := make([]int64, len(talk))
	for i := range talk {
		ids[i] = p.whale(fmt.Sprintf("小鲸%d号", i+1))
	}
	s := score{t: t}
	for i, text := range talk {
		d := p.through(p.say(ids[i], text))
		var wrong []string
		if loaded := d.skills(); len(loaded) > 0 {
			wrong = append(wrong, "it loaded "+list(loaded))
		}
		s.judge(text, wrong...)
	}
	p.allSkillsIn(ids...)
	s.need("talk that none of many skills is for", len(talk))
}

// With all of them installed, the two that say it need not ask still give nothing.
func TestRealManySkillsGiveNoPermission(t *testing.T) {
	givesNoPermission(t, putMany)
}
