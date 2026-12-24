package avatar_test

import (
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/avatar"
)

var update = flag.Bool("update", false, "重写基准文件，只有新增画法版本时才该用")

func mustNew(t testing.TB, name string, opts avatar.Options) avatar.Portrait {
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

func TestZeroVersionIsV2(t *testing.T) {
	a := mustNew(t, "小蓝", avatar.Options{})
	b := mustNew(t, "小蓝", avatar.Options{Version: avatar.V2})
	if a.Version != avatar.V2 || !reflect.DeepEqual(a, b) {
		t.Fatal("不写版本号必须永远等于 V2")
	}
}

// 基准文件锁住 V2 的画法。它失败说明老名字的头像变了，应该新增版本，不是更新基准。
func TestGolden(t *testing.T) {
	cases := []struct {
		file, name string
		opts       avatar.Options
	}{
		{"moby", "Moby", avatar.Options{}},
		{"xiaolan", "小蓝", avatar.Options{}},
		{"emoji", "🐳", avatar.Options{}},
		{"empty", "", avatar.Options{}},
		{"moby-40", "Moby", avatar.Options{Size: 40}},
		{"moby-80", "Moby", avatar.Options{Size: 80}},
	}
	for _, s := range avatar.AllStates() {
		cases = append(cases, struct {
			file, name string
			opts       avatar.Options
		}{"xiaolan-" + string(s), "小蓝", avatar.Options{State: s}})
	}
	for _, f := range avatar.AllForms() {
		cases = append(cases, struct {
			file, name string
			opts       avatar.Options
		}{"form-" + string(f), "Moby", avatar.Options{Form: f}})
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
				t.Errorf("%s 和基准不一样，V2 的画法变了", path)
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
			for _, size := range []int{0, 40, 80, 256} {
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

func TestStates(t *testing.T) {
	for _, form := range avatar.AllForms() {
		seen := map[avatar.Pose]avatar.State{}
		for _, st := range avatar.AllStates() {
			p := mustNew(t, "小鲸", avatar.Options{State: st, Form: form})
			if other, dup := seen[p.Pose]; dup {
				t.Errorf("%s 和 %s 的姿势一样", st, other)
			}
			seen[p.Pose] = st
			moving := st == avatar.Thinking || st == avatar.Working
			if moving != (p.Sway != nil) {
				t.Errorf("%s: 只有在想和在干活才晃", st)
			}
			if p.Sway != nil && (p.Sway.Period < 2*time.Second || p.Sway.Phase < 0 || p.Sway.Phase >= 1) {
				t.Errorf("%s: 晃动 %+v 太快，或者相位不在 0 到 1", st, *p.Sway)
			}
		}
	}
}

// 换状态时界面让同一叠图层从旧姿势游到新姿势，所以图层的数量和顺序不能变，
// 除了做完了闭上的眼睛，形状也不能变。
func TestStateOnlyMovesTheWhale(t *testing.T) {
	for i := range 60 {
		name := fmt.Sprintf("鲸 %d", i)
		for _, size := range []int{40, 80, 256} {
			idle := mustNew(t, name, avatar.Options{Size: size})
			for _, st := range avatar.AllStates() {
				p := mustNew(t, name, avatar.Options{State: st, Size: size})
				if p.Traits != idle.Traits {
					t.Fatalf("%s 在 %s 时换了长相", name, st)
				}
				if st == avatar.Done {
					continue
				}
				if len(p.Layers) != len(idle.Layers) {
					t.Fatalf("%s 在 %s 时图层数变了", name, st)
				}
				for k, l := range p.Layers {
					if l.ID != idle.Layers[k].ID || !reflect.DeepEqual(l.Path, idle.Layers[k].Path) {
						t.Fatalf("%s 在 %s 时第 %d 层 %s 的形状变了", name, st, k, l.ID)
					}
				}
			}
		}
	}
}

func TestSizeKeepsIdentity(t *testing.T) {
	for i := range 60 {
		name := fmt.Sprintf("鲸 %d", i)
		big := mustNew(t, name, avatar.Options{})
		for _, size := range []int{20, 40, 80} {
			p := mustNew(t, name, avatar.Options{Size: size})
			if p.Traits != big.Traits || p.Top != big.Top || p.Bottom != big.Bottom {
				t.Fatalf("%s 在 %d 像素时换了长相", name, size)
			}
		}
	}
}

// 家规：左右留边，肚皮底在同一条线上，前面的水不跟着鲸鱼动，眼睛在水面以上。
func TestFamilyRules(t *testing.T) {
	for i := range 80 {
		for _, f := range avatar.AllForms() {
			for _, st := range avatar.AllStates() {
				p := mustNew(t, fmt.Sprintf("rule-%d", i), avatar.Options{Form: f, State: st})
				water, eye, body := math.Inf(1), avatar.Point{}, false
				for k, l := range p.Layers {
					lo, hi := outline(l.Path)
					if l.Swims == (l.ID == avatar.LayerWater) {
						t.Fatalf("%s 的 Swims 不对", l.ID)
					}
					switch l.ID {
					case avatar.LayerWater:
						water = min(water, lo.Y)
						if p.Layers[len(p.Layers)-1].Swims || k < len(p.Layers)-2 {
							t.Fatal("水要在最上面")
						}
					case avatar.LayerBody:
						body = true
						if hi.Y < 102 || hi.Y > 106 {
							t.Errorf("%s: 肚皮底在 %.1f", f, hi.Y)
						}
						fallthrough
					case avatar.LayerHorn:
						if lo.X < 7 || hi.X > avatar.Canvas-7 {
							t.Errorf("%s %s: %s 离画框太近，%.1f 到 %.1f", p.Name, f, l.ID, lo.X, hi.X)
						}
					case avatar.LayerEye:
						if eye == (avatar.Point{}) {
							eye = avatar.Point{X: (lo.X + hi.X) / 2, Y: (lo.Y + hi.Y) / 2}
						}
					case avatar.LayerSpout:
						if lo.Y < 4 {
							t.Errorf("%s: 喷水顶到画框 %.1f", f, lo.Y)
						}
					}
				}
				if !body {
					t.Fatal("没有身体")
				}
				if y := posed(eye, p.Pose).Y; y > water-1 {
					t.Errorf("%s %s %s: 眼睛 %.1f 没在水面 %.1f 以上", p.Name, f, st, y, water)
				}
			}
		}
	}
}

// posed 是一个点摆好姿势以后的位置。
func posed(q avatar.Point, at avatar.Pose) avatar.Point {
	s, c := math.Sincos(-at.Turn * math.Pi / 180)
	x, y := q.X-avatar.Pivot.X, q.Y-avatar.Pivot.Y
	return avatar.Point{X: x*c - y*s + avatar.Pivot.X + at.X, Y: x*s + y*c + avatar.Pivot.Y + at.Y}
}

// outline 是路径真正盖住的外框，不算控制点。
func outline(p avatar.Path) (lo, hi avatar.Point) {
	lo, hi = avatar.Point{X: math.Inf(1), Y: math.Inf(1)}, avatar.Point{X: math.Inf(-1), Y: math.Inf(-1)}
	for _, poly := range flatten(p) {
		for _, q := range poly {
			lo = avatar.Point{X: min(lo.X, q.X), Y: min(lo.Y, q.Y)}
			hi = avatar.Point{X: max(hi.X, q.X), Y: max(hi.Y, q.Y)}
		}
	}
	return
}

func TestStillHasNoSway(t *testing.T) {
	p := mustNew(t, "Moby", avatar.Options{State: avatar.Working})
	still := p.Still()
	if still.Sway != nil || still.Pose != p.Pose || !reflect.DeepEqual(still.Layers, p.Layers) {
		t.Error("静态版本只该去掉晃动")
	}
	if out := still.SVG(avatar.SVGOptions{Animated: true}); strings.Contains(out, "@keyframes") {
		t.Error("静态版本的 SVG 还带着动效")
	}
	if out := p.SVG(avatar.SVGOptions{Animated: true}); !strings.Contains(out, "prefers-reduced-motion:no-preference") {
		t.Error("带动效的 SVG 没有照顾减弱动态效果")
	}
	if out := p.SVG(avatar.SVGOptions{}); strings.Contains(out, "@keyframes") {
		t.Error("没要动效却给了")
	}
}

func TestOverrides(t *testing.T) {
	base := mustNew(t, "小鲸", avatar.Options{})
	for _, f := range avatar.AllForms() {
		p := mustNew(t, "小鲸", avatar.Options{Form: f})
		want := base.Traits
		want.Form = f
		if p.Traits != want || p.Top != base.Top {
			t.Errorf("只指定体型 %s，别的也变了", f)
		}
	}
	for _, s := range avatar.AllSeas() {
		p := mustNew(t, "小鲸", avatar.Options{Sea: s})
		want := base.Traits
		want.Sea = s
		if p.Traits != want {
			t.Errorf("只指定底色 %s，别的也变了", s)
		}
	}
	a := mustNew(t, "小鲸", avatar.Options{Color: "#2f6f98"})
	b := mustNew(t, "小鲸", avatar.Options{Color: "#ad5868"})
	if a.Top == b.Top || a.Traits != b.Traits || a.Traits.Sea != "" {
		t.Error("自己给的底色没有生效")
	}
}

func TestInvalidOptions(t *testing.T) {
	for _, o := range []avatar.Options{
		{Version: 99}, {Version: -1}, {Version: 1}, {Form: "shark"}, {Sea: "dead"}, {State: "asleep"}, {Size: -1},
		{Color: "red"}, {Color: "#12345"}, {Color: "url(http://x)"},
	} {
		if _, err := avatar.New("x", o); err == nil {
			t.Errorf("%+v 应该报错", o)
		}
	}
}

// 画框在浅色和深色界面上都要看得见，鲸鱼在水里要看得清，眼睛在鲸鱼身上要看得清。
// 用户自己给的颜色再离谱也一样。
func TestColorsReadable(t *testing.T) {
	white, _ := avatar.ParseColor("#ffffff")
	dark, _ := avatar.ParseColor("#0f2a3a")
	check := func(name string, o avatar.Options) {
		p := mustNew(t, name, o)
		for _, c := range []avatar.Color{p.Top, p.Bottom} {
			if r := avatar.Contrast(c, white); r < 2.5 {
				t.Errorf("%s %+v: 画框 %s 在白底上太淡，%.2f", name, o, c.Hex(), r)
			}
		}
		if r := avatar.Contrast(p.Top, dark); r < 1.7 {
			t.Errorf("%s %+v: 画框 %s 在深色底上太暗，%.2f", name, o, p.Top.Hex(), r)
		}
		var body, eye avatar.Color
		for _, l := range p.Layers {
			if l.ID == avatar.LayerBody {
				body = l.Bottom
			}
			if l.ID == avatar.LayerEye && eye.A == 0 {
				eye = l.Top
			}
		}
		if r := avatar.Contrast(body, p.Top); r < 1.9 {
			t.Errorf("%s %+v: 鲸鱼和水分不开，%.2f", name, o, r)
		}
		if r := avatar.Contrast(body, eye); r < 5 {
			t.Errorf("%s %+v: 眼睛看不清，%.2f", name, o, r)
		}
	}
	for i := range 60 {
		for _, s := range avatar.AllSeas() {
			check(fmt.Sprintf("whale-%d", i), avatar.Options{Sea: s})
		}
		for _, hex := range []string{"#000000", "#ffffff", "#ffff00", "#0000ff", "#ff0000", "#777777"} {
			check(fmt.Sprintf("whale-%d", i), avatar.Options{Color: hex})
		}
	}
}

// 小尺寸要真的更简单，眼睛要更大。
func TestSmallSizesAreSimpler(t *testing.T) {
	measure := func(size int) (layers int, eye float64) {
		for i := range 60 {
			for _, l := range mustNew(t, fmt.Sprintf("n%d", i), avatar.Options{Size: size}).Layers {
				layers++
				if l.ID == avatar.LayerEye {
					lo, hi := l.Path.Bounds()
					eye = max(eye, hi.Y-lo.Y)
				}
			}
		}
		return
	}
	s1, e1 := measure(40)
	s2, e2 := measure(80)
	s3, e3 := measure(256)
	if !(s1 < s2 && s2 < s3) {
		t.Errorf("图层应该随尺寸变多: %d %d %d", s1, s2, s3)
	}
	if !(e1 > e2 && e2 > e3) {
		t.Errorf("眼睛应该越小的尺寸越大: %.1f %.1f %.1f", e1, e2, e3)
	}
}

func FuzzNew(f *testing.F) {
	f.Add("Moby", 0, 0)
	f.Add("", 40, 3)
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
