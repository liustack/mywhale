package fake

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/liustack/mywhale/app/artifacts"
)

// borrowed are files every Mac has, linked to and not copied: a photograph
// with something to zoom into, and a short film, the first there is.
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

// Exhibit puts one of every kind of file first among those of the main whale,
// each next to another kind, for the sketch of the gallery (-gallery). What
// this Mac does not have is left out.
func (w *World) Exhibit() {
	var sheets []sheetOf
	for i := range 8 {
		sh := sheetOf{title: fmt.Sprintf("Scroll test, run %d", i+1)}
		for j := range 28 {
			sh.lines = append(sh.lines, fmt.Sprintf("frame %4d   %4.1f ms   %5d rows", (i*28+j)*25, 1.2+float64((i*7+j*5)%31)/10, 1000+i*200))
		}
		sheets = append(sheets, sh)
	}
	const report = "runs.pdf"
	if err := put(w.at(papers+"/"+report), pdfOf(sheets)); err != nil {
		log.Println("fake: a file of the demo is not there:", err)
	}
	for name, data := range map[string][]byte{
		"行程说明.docx": docx("东京五天", "3 月 26 日到成田，下午去上野公园。", "3 月 27 日浅草寺，傍晚沿隅田川走走。", "酒店要能洗衣服，离地铁站走路 8 分钟以内。"),
		"预算.xlsx": xlsx("预算", []string{"项目", "日元", "人民币"}, []string{"机票", "86000", "4100"}, []string{"酒店", "120000", "5700"},
			[]string{"吃饭", "45000", "2150"}, []string{"交通", "15000", "720"}),
		"发布会.pptx": pptx([]string{"1.4 发版", "滚动最慢一帧 6.4 毫秒", "启动从 1.36 秒降到 0.23 秒"}, []string{"接下来", "只测过 macOS 26 和 27", "文档站默认换成英文"}),
	} {
		if err := put(w.at(papers+"/"+name), data); err != nil {
			log.Println("fake: a file of the demo is not there:", err)
		}
	}
	for _, b := range borrowed {
		if err := borrow(w.at(papers+"/"+b.name), b.from); err != nil {
			log.Println("fake: a file of the demo is not there:", err)
		}
	}
	var out []artifacts.File
	for _, name := range []string{"对比图-浅色.png", "photo.heic", report, "film.mov", "行程说明.docx", "对比图-深色.png", "预算.xlsx", "生词表.csv", "发布会.pptx", "上一版.png", lantern, "五天行程.md"} {
		path := papers + "/" + name
		if w.size(path) == 0 {
			continue
		}
		out = append(out, artifacts.File{ID: int64(881 + len(out)), Whale: Main, Name: name, Path: w.at(path), Size: w.size(path),
			At: w.now().Add(-time.Duration(len(out)) * time.Minute), Group: artifacts.Today, Modified: w.made(path)})
	}
	w.mu.Lock()
	w.files[Main] = append(out, w.files[Main]...)
	w.mu.Unlock()
}

// borrow links path to the first of from that is there.
func borrow(path string, from []string) error {
	for _, f := range from {
		if _, err := os.Stat(f); err != nil {
			continue
		}
		if to, err := os.Readlink(path); err == nil && to == f {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return os.Symlink(f, path)
	}
	return nil
}
