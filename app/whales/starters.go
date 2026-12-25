package whales

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// job 是一类职责。职责是用户写的，和界面说哪种语言没关系，所以中英两种说法一起认。
type job struct {
	words []string       // 中文的说法，出现就算
	latin *regexp.Regexp // 英文的说法，要从一个词的开头认到结尾：syntax 里的 tax 不算
	asks  [3]func() string
}

func latin(words string) *regexp.Regexp { return regexp.MustCompile(`(?i)\b(` + words + `)\b`) }

// jobs 是常见的几类职责，和各自能马上开始的三件事。先写的先算。
var jobs = []job{
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"翻译", "互译", "译成", "本地化"},
		latin: latin(`translat\w*|locali[sz]\w*`),
		asks:  [3]func() string{locales.StarterTranslate1, locales.StarterTranslate2, locales.StarterTranslate3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"口语", "英语", "外语", "日语", "背单词"},
		latin: latin(`languages?|english|spanish|french|german|japanese|chinese|speaking|spoken|vocabulary`),
		asks:  [3]func() string{locales.StarterLanguage1, locales.StarterLanguage2, locales.StarterLanguage3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"记账", "对账", "账单", "账目", "发票", "报销", "财务", "税"},
		latin: latin(`bookkeep\w*|accounting|accountant|invoices?|receipts?|expenses?|financ\w*|tax(es)?|budgets?|reconcil\w*`),
		asks:  [3]func() string{locales.StarterMoney1, locales.StarterMoney2, locales.StarterMoney3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"构建", "监控", "盯着", "值班", "测试", "运维"},
		latin: latin(`builds?|monitor\w*|watch\w*|on[- ]call|tests?|testing|ops|devops`),
		asks:  [3]func() string{locales.StarterWatch1, locales.StarterWatch2, locales.StarterWatch3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"代码", "开发", "程序", "编程", "修 bug", "重构"},
		latin: latin(`code|coding|codebase|developer|development|programm\w*|bugs?|refactor\w*`),
		asks:  [3]func() string{locales.StarterCode1, locales.StarterCode2, locales.StarterCode3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"邮件", "客服", "回信"},
		latin: latin(`e-?mails?|mail|inbox|support`),
		asks:  [3]func() string{locales.StarterMail1, locales.StarterMail2, locales.StarterMail3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"资料", "调研", "研究", "搜集", "论文", "新闻"},
		latin: latin(`research\w*|papers?|news|study|studies`),
		asks:  [3]func() string{locales.StarterResearch1, locales.StarterResearch2, locales.StarterResearch3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"写稿", "改稿", "文案", "写作", "公众号", "编辑", "文章"},
		latin: latin(`writ(e|es|er|ing)|edit(s|or|ing)?|copywrit\w*|blogs?|articles?|newsletters?`),
		asks:  [3]func() string{locales.StarterWriting1, locales.StarterWriting2, locales.StarterWriting3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"日报", "周报", "会议", "日程", "提醒"},
		latin: latin(`reports?|meetings?|calendars?|schedules?|remind\w*`),
		asks:  [3]func() string{locales.StarterReport1, locales.StarterReport2, locales.StarterReport3},
	},
	{
		// i18n: 认职责里的字，不是说给用户听的
		words: []string{"文件", "整理", "归类", "下载", "照片"},
		latin: latin(`files?|folders?|sort\w*|organi[sz]\w*|tid(y|ies|ying)|downloads?|photos?`),
		asks:  [3]func() string{locales.StarterFiles1, locales.StarterFiles2, locales.StarterFiles3},
	},
}

// Starters 是跟一头还没说过话的鲸鱼能先说的三句，照它的职责来。认不出是哪一类，就把职责说进话里。
// 没定职责的，三句都是在给它派一件长期的事。
func Starters(duty string) [3]string {
	duty = strings.TrimSpace(duty)
	if duty == "" {
		return [3]string{locales.StarterNoJob1(), locales.StarterNoJob2(), locales.StarterNoJob3()}
	}
	for _, j := range jobs {
		if j.latin.MatchString(duty) || slices.ContainsFunc(j.words, func(w string) bool { return strings.Contains(duty, w) }) {
			return [3]string{j.asks[0](), j.asks[1](), j.asks[2]()}
		}
	}
	// 同样长的一行，拉丁字母放得下的字数是汉字的两倍多。
	most := 40
	if strings.ContainsFunc(duty, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		most = 16
	}
	as := kit.Fold(duty, most)
	return [3]string{locales.StarterJob1(as), locales.StarterJob2(as), locales.StarterJob3(as)}
}
