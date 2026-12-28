package fake

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/liustack/mywhale/app/artifacts"
)

// borrowed are files every Mac has: a photograph with something to zoom into,
// and a short film, the first there is. They are copied, as what a whale hands
// over is a file and no link to one.
var borrowed = []struct {
	name string
	from []string
}{
	{"photo.heic", []string{"/System/Library/Desktop Pictures/Mac Blue.heic", "/System/Library/Desktop Pictures/Sonoma.heic"}},
	{"film.mov", []string{
		"/System/Library/CoreServices/NotificationCenter.app/Contents/Resources/mac_widgets-edu_full.mov",
		"/System/Library/CoreServices/ControlCenter.app/Contents/Resources/BentoGalleryIntroduction.mov",
	}},
}

// exhibits is the order they come in, each next to another kind.
var exhibits = []string{"对比图-浅色.png", "photo.heic", "runs.pdf", "film.mov", "行程说明.docx", "对比图-深色.png", "预算.xlsx", "生词表.csv", "发布会.pptx",
	"断网重发.mp4", "怎么装.txt", lantern, "上一版.png", "五天行程.md"}

// Exhibits writes one of every kind of file the gallery shows to dir, for the
// demos and the checks of it, and gives their paths. What this Mac does not
// have is left out.
func Exhibits(dir string) (paths []string, err error) {
	var sheets []sheetOf
	for i := range 8 {
		sh := sheetOf{title: fmt.Sprintf("Scroll test, run %d", i+1)}
		for j := range 28 {
			sh.lines = append(sh.lines, fmt.Sprintf("frame %4d   %4.1f ms   %5d rows", (i*28+j)*25, 1.2+float64((i*7+j*5)%31)/10, 1000+i*200))
		}
		sheets = append(sheets, sh)
	}
	data := map[string][]byte{
		"runs.pdf":  pdfOf(sheets),
		"行程说明.docx": docx("东京五天", "3 月 26 日到成田，下午去上野公园。", "3 月 27 日浅草寺，傍晚沿隅田川走走。", "酒店要能洗衣服，离地铁站走路 8 分钟以内。"),
		"预算.xlsx": xlsx("预算", []string{"项目", "日元", "人民币"}, []string{"机票", "86000", "4100"}, []string{"酒店", "120000", "5700"},
			[]string{"吃饭", "45000", "2150"}, []string{"交通", "15000", "720"}),
		"发布会.pptx": pptx([]string{"1.4 发版", "滚动最慢一帧 6.4 毫秒", "启动从 1.36 秒降到 0.23 秒"}, []string{"接下来", "只测过 macOS 26 和 27", "文档站默认换成英文"}),
		"怎么装.txt":  []byte("1. 把下载的压缩包打开\n2. 拖进「应用程序」\n3. 第一次打开时点「打开」\n\n要 macOS 26 以上。\n"),
	}
	for _, b := range borrowed {
		for _, from := range b.from {
			if got, err := os.ReadFile(from); err == nil {
				data[b.name] = got
				break
			}
		}
	}
	all := contents()
	for _, name := range exhibits {
		got, ok := data[name]
		if !ok {
			got, ok = all[papers+"/"+name]
		}
		if !ok {
			continue // not on this Mac
		}
		at := filepath.Join(dir, name)
		if err := put(at, got); err != nil {
			return nil, err
		}
		paths = append(paths, at)
	}
	return paths, nil
}

// Exhibit puts one of every kind of file first among those of the main whale,
// for the gallery with made up data (-fake -gallery).
func (w *World) Exhibit() {
	paths, err := Exhibits(w.at(papers))
	if err != nil {
		log.Println("fake: the files of the demo are not there:", err)
	}
	var out []artifacts.File
	for _, at := range paths {
		name := filepath.Base(at)
		path := papers + "/" + name
		out = append(out, artifacts.File{ID: int64(881 + len(out)), Whale: Main, Name: name, Path: at, Size: w.size(path),
			At: w.now().Add(-time.Duration(len(out)) * time.Minute), Group: artifacts.Today, Modified: w.made(path)})
	}
	w.mu.Lock()
	w.files[Main] = append(out, w.files[Main]...)
	w.mu.Unlock()
}
