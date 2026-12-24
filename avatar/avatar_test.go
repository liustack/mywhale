package avatar_test

import (
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/avatar"
)

var update = flag.Bool("update", false, "重写基准文件，只有新增画法版本时才该用")

func mustNew(t testing.TB, name string, opts avatar.Options) avatar.Avatar {
	t.Helper()
	a, err := avatar.New(name, opts)
	if err != nil {
		t.Fatalf("New(%q, %+v): %v", name, opts, err)
	}
	return a
}

func TestSameNameSameAvatar(t *testing.T) {
	for _, name := range []string{"", "小蓝", "Moby", "🐳", "👨‍👩‍👧‍👦", " ", "a\x00b", "\xff\xfe", strings.Repeat("鲸", 5000)} {
		a := mustNew(t, name, avatar.Options{})
		b := mustNew(t, name, avatar.Options{})
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%.20q 两次生成的描述不一样", name)
		}
		if a.SVG(avatar.SVGOptions{}) != b.SVG(avatar.SVGOptions{}) {
			t.Errorf("%.20q 两次生成的 SVG 不一样", name)
		}
	}
}

func TestZeroVersionIsV1(t *testing.T) {
	a := mustNew(t, "小蓝", avatar.Options{})
	b := mustNew(t, "小蓝", avatar.Options{Version: avatar.V1})
	if a.Version != avatar.V1 || !reflect.DeepEqual(a, b) {
		t.Fatal("不写版本号必须永远等于 V1")
	}
}

// 基准文件锁住 V1 的画法。它失败说明老名字的头像变了，应该新增版本，不是更新基准。
func TestGolden(t *testing.T) {
	cases := []struct {
		file, name string
		opts       avatar.Options
	}{
		{"moby", "Moby", avatar.Options{}},
		{"xiaolan", "小蓝", avatar.Options{}},
		{"emoji", "🐳", avatar.Options{}},
		{"empty", "", avatar.Options{}},
		{"moby-16", "Moby", avatar.Options{Size: 16}},
		{"moby-32", "Moby", avatar.Options{Size: 32}},
		{"moby-circle", "Moby", avatar.Options{Frame: avatar.FrameCircle}},
	}
	for _, s := range avatar.AllStates() {
		cases = append(cases, struct {
			file, name string
			opts       avatar.Options
		}{"xiaolan-" + string(s), "小蓝", avatar.Options{State: s}})
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			got := mustNew(t, c.name, c.opts).SVG(avatar.SVGOptions{Animated: true})
			path := filepath.Join("testdata", c.file+".svg")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("%s 和基准不一样，V1 的画法变了", path)
			}
		})
	}
}

func checkSVG(t testing.TB, svg string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(svg))
	ids := map[string]bool{}
	var refs []string
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("不是合法的 XML: %v", err)
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch el.Name.Local {
		case "image", "script", "foreignObject", "use", "a", "text":
			t.Errorf("不该出现 <%s>", el.Name.Local)
		}
		for _, a := range el.Attr {
			switch {
			case a.Name.Local == "id":
				if ids[a.Value] {
					t.Errorf("id %q 重复", a.Value)
				}
				ids[a.Value] = true
			case a.Name.Local == "href" || a.Name.Local == "src" || strings.HasPrefix(a.Name.Local, "on"):
				t.Errorf("不该出现属性 %s", a.Name.Local)
			case strings.HasPrefix(a.Value, "url("):
				if !strings.HasPrefix(a.Value, "url(#") {
					t.Errorf("外部引用 %s", a.Value)
				}
				refs = append(refs, strings.TrimSuffix(strings.TrimPrefix(a.Value, "url(#"), ")"))
			}
			if strings.Contains(a.Value, "NaN") || strings.Contains(a.Value, "Inf") {
				t.Errorf("坏数字 %s=%q", a.Name.Local, a.Value)
			}
		}
	}
	for _, r := range refs {
		if !ids[r] {
			t.Errorf("引用了不存在的 id %q", r)
		}
	}
	body := strings.ReplaceAll(svg, "http://www.w3.org/2000/svg", "")
	for _, bad := range []string{"http:", "https:", "@import", "data:"} {
		if strings.Contains(strings.ToLower(body), bad) && !strings.Contains(body, "<title>") {
			t.Errorf("SVG 里有外部引用 %q", bad)
		}
	}
}

func TestSVGIsSelfContained(t *testing.T) {
	for _, name := range []string{"", "Moby", "小蓝", "<script>&\"'</title>", "\x00\x01\xff", "🐳"} {
		for _, st := range avatar.AllStates() {
			for _, size := range []int{0, 16, 32, 256} {
				a := mustNew(t, name, avatar.Options{State: st, Size: size})
				for _, anim := range []bool{false, true} {
					checkSVG(t, a.SVG(avatar.SVGOptions{Animated: anim}))
					checkSVG(t, a.SVG(avatar.SVGOptions{Animated: anim, Title: name}))
				}
			}
		}
	}
}

// 几张头像内嵌进同一个网页时，渐变的 id 不能串。
func TestSVGIDsDoNotCollide(t *testing.T) {
	a := mustNew(t, "Moby", avatar.Options{}).SVG(avatar.SVGOptions{Animated: true})
	b := mustNew(t, "小蓝", avatar.Options{}).SVG(avatar.SVGOptions{Animated: true})
	c := mustNew(t, "Moby", avatar.Options{State: avatar.Working}).SVG(avatar.SVGOptions{Animated: true})
	checkSVG(t, "<div>"+a+b+c+"</div>")
}

func walk(parts []avatar.Part, f func(avatar.Part)) {
	for _, p := range parts {
		f(p)
		walk(p.Children, f)
	}
}

func TestStates(t *testing.T) {
	seen := map[string]avatar.State{}
	for _, st := range avatar.AllStates() {
		a := mustNew(t, "小蓝", avatar.Options{State: st})
		still := a.SVG(avatar.SVGOptions{})
		if other, dup := seen[still]; dup {
			t.Errorf("%s 和 %s 的静态造型一样", st, other)
		}
		seen[still] = st

		ids := map[avatar.PartID]int{}
		walk(a.Parts, func(p avatar.Part) { ids[p.ID]++ })
		for id, n := range ids {
			if n > 1 {
				t.Errorf("%s: 部件 %s 出现了 %d 次", st, id, n)
			}
		}
		if len(a.Motions) == 0 {
			t.Errorf("%s 没有动效描述", st)
		}
		for _, m := range a.Motions {
			if ids[m.Part] == 0 {
				t.Errorf("%s: 动效指向不存在的部件 %s", st, m.Part)
			}
			if m.Period < time.Second {
				t.Errorf("%s: %s 的周期 %v 太快，一列头像会显得闹", st, m.Part, m.Period)
			}
			k := m.Keyframes
			if len(k) < 2 || k[0].At != 0 || k[len(k)-1].At != 1 {
				t.Fatalf("%s: %s 的关键帧没有从 0 走到 1", st, m.Part)
			}
			for i := 1; i < len(k); i++ {
				if k[i].At <= k[i-1].At {
					t.Errorf("%s: %s 的关键帧顺序不对", st, m.Part)
				}
			}
			if rest := m.Property.Rest(); k[0].Value != rest || k[len(k)-1].Value != rest {
				t.Errorf("%s: %s 的 %s 没有从静止姿态出发并回到静止姿态", st, m.Part, m.Property)
			}
		}
	}
}

func TestStillHasNoMotion(t *testing.T) {
	for _, st := range avatar.AllStates() {
		a := mustNew(t, "Moby", avatar.Options{State: st})
		s := a.Still()
		if len(s.Motions) != 0 {
			t.Errorf("%s: 静态版本还带着动效", st)
		}
		if !reflect.DeepEqual(a.Parts, s.Parts) {
			t.Errorf("%s: 静态版本的画面变了", st)
		}
		if out := s.SVG(avatar.SVGOptions{Animated: true}); strings.Contains(out, "@keyframes") {
			t.Errorf("%s: 静态版本的 SVG 还带着动效", st)
		}
		if out := a.SVG(avatar.SVGOptions{Animated: true}); !strings.Contains(out, "prefers-reduced-motion") {
			t.Errorf("%s: 带动效的 SVG 没有照顾减弱动态效果", st)
		}
	}
}

// 换状态不能换脸：同一头鲸鱼在任何状态下体型、花纹、颜色都一样。
func TestStateKeepsIdentity(t *testing.T) {
	for i := range 50 {
		name := fmt.Sprintf("鲸 %d", i)
		idle := mustNew(t, name, avatar.Options{})
		for _, st := range avatar.AllStates() {
			for _, size := range []int{16, 32, 256} {
				a := mustNew(t, name, avatar.Options{State: st, Size: size})
				if a.Traits != idle.Traits || a.Colors != idle.Colors {
					t.Fatalf("%s 在 %s 状态、%d 像素时换了长相", name, st, size)
				}
			}
		}
	}
}

func TestOverrides(t *testing.T) {
	base := mustNew(t, "小蓝", avatar.Options{})
	for _, sp := range avatar.AllSpecies() {
		a := mustNew(t, "小蓝", avatar.Options{Species: sp})
		if a.Traits.Species != sp {
			t.Errorf("指定 %s 得到 %s", sp, a.Traits.Species)
		}
		if a.Traits.Pattern != base.Traits.Pattern || a.Traits.Pose != base.Traits.Pose || a.Colors.Background != base.Colors.Background {
			t.Errorf("只换造型，别的维度却跟着变了")
		}
	}
	for _, p := range avatar.AllPoses() {
		if a := mustNew(t, "小蓝", avatar.Options{Pose: p}); a.Traits.Pose != p {
			t.Errorf("指定姿态 %s 得到 %s", p, a.Traits.Pose)
		}
	}
	for _, p := range avatar.AllPatterns() {
		if a := mustNew(t, "小蓝", avatar.Options{Pattern: p}); a.Traits.Pattern != p {
			t.Errorf("指定花纹 %s 得到 %s", p, a.Traits.Pattern)
		}
	}
	for _, p := range avatar.AllSceneries() {
		if a := mustNew(t, "小蓝", avatar.Options{Scenery: p}); a.Traits.Scenery != p {
			t.Errorf("指定背景 %s 得到 %s", p, a.Traits.Scenery)
		}
	}
	for _, hex := range []string{"#ff3b30", "#000000", "#FFFFFF", "#808000", "#777777"} {
		a := mustNew(t, "小蓝", avatar.Options{Color: hex})
		if got := a.Colors.Body.Hex(); !strings.EqualFold(got, hex) {
			t.Errorf("指定体色 %s 得到 %s", hex, got)
		}
		if c := avatar.Contrast(a.Colors.Body, a.Colors.Background); c < 1.35 {
			t.Errorf("体色 %s 和自动配的背景 %s 分不开，对比度 %.2f", hex, a.Colors.Background.Hex(), c)
		}
		b := mustNew(t, "小蓝", avatar.Options{Background: hex})
		if got := b.Colors.Background.Hex(); !strings.EqualFold(got, hex) {
			t.Errorf("指定背景 %s 得到 %s", hex, got)
		}
		if c := avatar.Contrast(b.Colors.Body, b.Colors.Background); c < 1.35 {
			t.Errorf("背景 %s 和自动配的体色 %s 分不开，对比度 %.2f", hex, b.Colors.Body.Hex(), c)
		}
	}
}

func TestInvalidOptions(t *testing.T) {
	for _, o := range []avatar.Options{
		{Version: 99}, {Version: -1}, {Species: "shark"}, {Pose: "sit"}, {Pattern: "plaid"},
		{Scenery: "moon base"}, {State: "asleep"}, {Frame: "star"}, {Size: -1},
		{Color: "red"}, {Color: "#12345"}, {Background: "url(http://x)"},
	} {
		if _, err := avatar.New("x", o); err == nil {
			t.Errorf("%+v 应该报错", o)
		}
	}
}

// 任何名字的主色都要在浅色和深色窗口上看得见，身体也要和背景分得开。
func TestColorsReadable(t *testing.T) {
	white, _ := avatar.ParseColor("#ffffff")
	dark, _ := avatar.ParseColor("#1e1e1e")
	for i := range 3000 {
		a := mustNew(t, fmt.Sprintf("whale-%d", i), avatar.Options{})
		if c := avatar.Contrast(a.Colors.Body, a.Colors.Background); c < 1.7 {
			t.Errorf("%s: 身体和背景对比度只有 %.2f", a.Name, c)
		}
		if c := avatar.Contrast(a.Colors.Background, white); c < 1.2 {
			t.Errorf("%s: 背景 %s 在白底上看不见，对比度 %.2f", a.Name, a.Colors.Background.Hex(), c)
		}
		if c := avatar.Contrast(a.Colors.Background, dark); c < 1.3 {
			t.Errorf("%s: 背景 %s 在深色底上看不见，对比度 %.2f", a.Name, a.Colors.Background.Hex(), c)
		}
	}
}

// 小尺寸要真的更简单。
func TestSmallSizesAreSimpler(t *testing.T) {
	count := func(size int) (n int) {
		for i := range 40 {
			a := mustNew(t, fmt.Sprintf("n%d", i), avatar.Options{Size: size})
			walk(a.Parts, func(p avatar.Part) { n += len(p.Shapes) })
		}
		return
	}
	s, m, l := count(16), count(32), count(128)
	if !(s < m && m < l) {
		t.Errorf("形状数量应该随尺寸变多: 16px=%d 32px=%d 128px=%d", s, m, l)
	}
}

func FuzzNew(f *testing.F) {
	f.Add("Moby", 0, 0)
	f.Add("", 16, 3)
	f.Add("\xff<&>]]>", 40, 5)
	f.Fuzz(func(t *testing.T, name string, size, state int) {
		size = int(uint(size) % 1024)
		states := avatar.AllStates()
		a := mustNew(t, name, avatar.Options{Size: size, State: states[uint(state)%uint(len(states))]})
		checkSVG(t, a.SVG(avatar.SVGOptions{Animated: true, Title: name}))
	})
}

func BenchmarkNew(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		mustNew(b, "小蓝", avatar.Options{State: avatar.Working})
	}
}

func BenchmarkSVG(b *testing.B) {
	b.ReportAllocs()
	a := mustNew(b, "小蓝", avatar.Options{State: avatar.Working})
	for b.Loop() {
		a.SVG(avatar.SVGOptions{Animated: true})
	}
}

// 首次显示一整列也不能让人等。上限放得很宽，只拦数量级上的退步。
func TestFastEnough(t *testing.T) {
	start := time.Now()
	const n = 200
	for i := range n {
		mustNew(t, fmt.Sprint(i), avatar.Options{}).SVG(avatar.SVGOptions{})
	}
	if per := time.Since(start) / n; per > 5*time.Millisecond {
		t.Errorf("生成一个头像要 %v", per)
	}
}
