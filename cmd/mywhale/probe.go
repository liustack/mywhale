package main

import (
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/app/gallery"
)

// probe opens the gallery on every file in dir, one after another and twice
// over, so the time it takes to settle can be watched without a click. Only
// for the sketch, with MYWHALE_GALLERY_PROBE set to the folder of the demo.
func probe(w *mygo.Window, v *gallery.Viewer, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Println("probe:", err)
		return
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(paths)
	stamp := func(what string, i int) {
		log.Printf("probe %s %s %d %s", time.Now().Format("15:04:05.000"), what, i, filepath.Base(paths[i]))
	}
	time.Sleep(3 * time.Second)
	for round := range 2 {
		for i := range paths {
			stamp("show", i)
			w.Update(func() { v.Show(paths, i, nil) })
			time.Sleep(3 * time.Second)
			stamp("hide", i)
			w.Update(v.Hide)
			time.Sleep(1500 * time.Millisecond)
		}
		log.Printf("probe round %d over", round+1)
	}
}
