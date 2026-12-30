package locales_test

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"
)

const source = "en"

type described struct {
	Description  string
	Placeholders map[string]struct{ Type string }
}

// catalog 读一种语言的目录：每一条说什么，和给译者的说明。
func catalog(t *testing.T, tag string) (says map[string]string, about map[string]described) {
	t.Helper()
	raw, err := os.ReadFile(tag + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatalf("%s.json: %v", tag, err)
	}
	says, about = map[string]string{}, map[string]described{}
	for key, v := range all {
		var to any
		switch {
		case strings.HasPrefix(key, "@@"):
			continue
		case strings.HasPrefix(key, "@"):
			var d described
			to = &d
			if err := json.Unmarshal(v, to); err != nil {
				t.Fatalf("%s.json 的 %s: %v", tag, key, err)
			}
			about[key[1:]] = d
		default:
			var s string
			to = &s
			if err := json.Unmarshal(v, to); err != nil {
				t.Fatalf("%s.json 的 %s: %v", tag, key, err)
			}
			says[key] = s
		}
	}
	return says, about
}

// others 是源语言以外的每一种。
func others(t *testing.T) (tags []string) {
	t.Helper()
	files, err := filepath.Glob("*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if tag := strings.TrimSuffix(f, ".json"); tag != source {
			tags = append(tags, tag)
		}
	}
	if len(tags) == 0 {
		t.Fatal("除了源语言一种都没有")
	}
	return tags
}

func arguments(t *testing.T, tag, key, says string) []string {
	t.Helper()
	m, err := i18n.ParseMessage(says)
	if err != nil {
		t.Errorf("%s 的 %s 写错了：%v", tag, key, err)
		return nil
	}
	var names []string
	for _, a := range m.Args() {
		names = append(names, a.Name)
	}
	slices.Sort(names)
	return names
}

// 少一条不会报错，只会在中文界面里冒出一句英文，所以在这里挡。
func TestEveryLanguageSaysEverything(t *testing.T) {
	base, _ := catalog(t, source)
	for _, tag := range others(t) {
		says, _ := catalog(t, tag)
		for _, key := range slices.Sorted(maps.Keys(base)) {
			here, ok := says[key]
			switch {
			case !ok:
				t.Errorf("%s 里没有 %s", tag, key)
			case strings.TrimSpace(here) == "" || strings.TrimSpace(base[key]) == "":
				t.Errorf("%s 是空的", key)
			case !slices.Equal(arguments(t, source, key, base[key]), arguments(t, tag, key, here)):
				t.Errorf("%s 在 %s 和 %s 里带的参数不一样：%q，%q", key, source, tag, base[key], here)
			}
		}
		for key := range says {
			if _, ok := base[key]; !ok {
				t.Errorf("%s 里的 %s 在 %s 里没有", tag, key, source)
			}
		}
	}
}

// 译者看不到画面，只有这句说明。
func TestEveryMessageIsDescribed(t *testing.T) {
	base, about := catalog(t, source)
	for _, key := range slices.Sorted(maps.Keys(base)) {
		if strings.TrimSpace(about[key].Description) == "" {
			t.Errorf("%s 没写它在哪个画面、什么时候出现", key)
		}
		for _, name := range arguments(t, source, key, base[key]) {
			if about[key].Placeholders[name].Type == "" {
				t.Errorf("%s 的参数 %s 没写是什么类型", key, name)
			}
		}
	}
}

// 英文用弯的引号和撇号，用省略号那一个字，不用破折号。中文不混进英文的标点。
func TestPunctuation(t *testing.T) {
	base, _ := catalog(t, source)
	straight := regexp.MustCompile(`["']|\.\.\.|[—–;]|\p{Han}`)
	for key, says := range base {
		if bad := straight.FindString(says); bad != "" && !strings.HasSuffix(key, "Words") {
			t.Errorf("en 的 %s 里有 %q：%s", key, bad, says)
		}
	}
	han, _ := catalog(t, "zh-Hans")
	mixed := regexp.MustCompile(`\p{Han}[,;:?!]|[“”；]|——`)
	for key, says := range han {
		if bad := mixed.FindString(says); bad != "" && !strings.HasSuffix(key, "Words") {
			t.Errorf("zh-Hans 的 %s 里有 %q：%s", key, bad, says)
		}
	}
}

// 生成的函数和目录对得上。对不上就跑 make generate。
func TestGeneratedCodeIsCurrent(t *testing.T) {
	cmd := exec.Command("go", "tool", "mygo", "i18n", "check", "-generated", ".")
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("跑 make generate：%v\n%s", err, out)
	}
}

// 目标不是考核：界面上哪一种语言都不出现打分、打卡、完成率一类的字眼。
func TestNoWordsOfScoring(t *testing.T) {
	words := regexp.MustCompile(`(?i)\b(KPI|OKR|completion rate|streak|check-in|score)\b|完成率|打卡|考核|进度条|绩效`)
	for _, tag := range append(others(t), source) {
		says, _ := catalog(t, tag)
		for _, key := range slices.Sorted(maps.Keys(says)) {
			if w := words.FindString(says[key]); w != "" {
				t.Errorf("%s 的 %s 说「%s」：%q", tag, key, w, says[key])
			}
		}
	}
}

// 交出去等结果的只有一个叫法：Thread，支线。早先的「task」「任务」不上界面。
func TestOneWordForAThread(t *testing.T) {
	old := regexp.MustCompile(`(?i)\btasks?\b|任务`)
	for _, tag := range append(others(t), source) {
		says, _ := catalog(t, tag)
		for _, key := range slices.Sorted(maps.Keys(says)) {
			if w := old.FindString(says[key]); w != "" {
				t.Errorf("%s 的 %s 说「%s」：%q", tag, key, w, says[key])
			}
		}
	}
}

// 用户没装过、也没听说过的零件不上界面。底下的程序写全名 DeepSeek Harness。
func TestNoPartsAreNamed(t *testing.T) {
	words := regexp.MustCompile(`(?i)\b(dsh|node|nodejs)\b`)
	known := []string{"browserNoNode"} // 这台电脑上哪里都找不到时，真的要用户自己装
	for _, tag := range append(others(t), source) {
		says, _ := catalog(t, tag)
		for _, key := range slices.Sorted(maps.Keys(says)) {
			if w := words.FindString(says[key]); w != "" && !slices.Contains(known, key) {
				t.Errorf("%s 的 %s 说「%s」：%q", tag, key, w, says[key])
			}
		}
	}
}

// 只做过一次的一步不写「1 time」：英文的单数那一支不带数。
func TestOneStepIsNotCounted(t *testing.T) {
	says, _ := catalog(t, source)
	for _, key := range slices.Sorted(maps.Keys(says)) {
		if strings.HasSuffix(key, "StepDid") && strings.Contains(says[key], "# time}") {
			t.Errorf("%s 一次也带数：%q", key, says[key])
		}
	}
}

// value 是收在一个参数上的一条，像「备份在 {folder}」：后面是路径、名字、原因这些值，不加句号。
var value = regexp.MustCompile(`\{[a-zA-Z]+\}$`)

// ending 是一句话最后那个字，ICU 的括号不算。收在参数上的给 0。
func ending(s string) rune {
	s = strings.TrimSpace(s)
	if value.MatchString(s) {
		return 0
	}
	s = strings.TrimRight(s, "}")
	r := []rune(s)
	if len(r) == 0 {
		return 0
	}
	return r[len(r)-1]
}

// 单独一句收不收句号看位置，见 design.md「文字」。两种语言在同一个位置，所以一条英文以句号收，
// 中文也以句号收，反过来也一样。
func TestBothLanguagesEndAlike(t *testing.T) {
	en, _ := catalog(t, source)
	zh, _ := catalog(t, "zh-Hans")
	for _, key := range slices.Sorted(maps.Keys(en)) {
		if (ending(en[key]) == '.') != (ending(zh[key]) == '。') {
			t.Errorf("%s 一边收句号一边不收：%q / %q", key, en[key], zh[key])
		}
	}
}

// 一条里有两句以上的，在哪个位置都每句收句号，最后一句也收。
var (
	twoEnglish = regexp.MustCompile(`[a-z0-9)’”][.?!] +[A-Z“]`)
	twoChinese = regexp.MustCompile(`[。？！]\s*[^\s}]`)
)

func TestSentencesEndWithAPeriod(t *testing.T) {
	for _, tag := range []string{source, "zh-Hans"} {
		says, _ := catalog(t, tag)
		for _, key := range slices.Sorted(maps.Keys(says)) {
			s := says[key]
			two := twoEnglish.MatchString(s)
			if tag != source {
				two = twoChinese.MatchString(s)
			}
			if end := ending(s); two && end != 0 && !strings.ContainsRune(".?!…。？！", end) {
				t.Errorf("%s 的 %s 有好几句，最后一句没收：%q", tag, key, s)
			}
		}
	}
}
