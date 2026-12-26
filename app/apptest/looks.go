package apptest

import (
	"context"
	"image"
	"os"
	"sync"

	"github.com/liustack/mywhale/app/files"
)

var looks sync.Map

// Draw is files.Draw that makes each picture once for all the tests of a run.
func Draw(ctx context.Context, path string, w, h, scale float32) (*image.RGBA, error) {
	type key struct {
		path        string
		w, h, scale float32
		size, at    int64
	}
	k := key{path: path, w: w, h: h, scale: scale}
	if info, err := os.Stat(path); err == nil {
		k.size, k.at = info.Size(), info.ModTime().UnixNano()
	}
	if got, ok := looks.Load(k); ok {
		return got.(*image.RGBA), nil
	}
	img, err := files.Draw(ctx, path, w, h, scale)
	if err == nil {
		looks.Store(k, img)
	}
	return img, err
}
