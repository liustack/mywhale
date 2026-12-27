package engine_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/memory"
)

// A folder goes along by its path. The whale may read it, and is not let in to
// write by that.
func TestAFolderGoesAlongByItsPath(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := real(t)
		before, err := w.Folders(ctx)
		w.Must(err)
		starts := len(w.Dsh.Starts())
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("memory_write", remember("听文件夹的", "看看", nil)) })
		_, err = w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "看看", Attachments: []engine.Attachment{{Path: dir, Name: filepath.Base(dir), MIME: engine.FolderMIME}}})
		w.Must(err)
		p := w.Dsh.Chat(id)[0]
		if len(p.Attachments) != 0 {
			t.Errorf("dsh was to upload %+v", p.Attachments)
		}
		contains(t, "what the whale is told", p.Text, "\n- folder: "+dir+"\n", "folder_request")
		if after, err := w.Folders(ctx); err != nil || !reflect.DeepEqual(after, before) || len(folders(w, id)) != 0 || len(w.Dsh.Starts()) != starts {
			t.Errorf("folders to write in went from %+v to %+v, %v", before, after, err)
		}
		if m := memories(t, w, id)[0]; m.Origin != memory.External {
			t.Errorf("what it read there is saved as %s, want external", m.Origin)
		}
	})
}

func TestALargeFileGoesAlongByItsPath(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		kept := inbox(w, id)
		_, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "看看", Attachments: []engine.Attachment{
			{Path: filepath.Join(kept, "刚好.mov"), Name: "刚好.mov", Size: engine.UploadLimit}, {Path: filepath.Join(kept, "多一点.mov"), Name: "多一点.mov", Size: engine.UploadLimit + 1},
		}})
		w.Must(err)
		p := w.Dsh.Chat(id)[0]
		if len(p.Attachments) != 1 || p.Attachments[0].Name != "刚好.mov" {
			t.Errorf("dsh was to upload %+v", p.Attachments)
		}
		contains(t, "what the whale is told", p.Text, "\n- file: "+filepath.Join(kept, "多一点.mov")+"\n")
		lacks(t, "what the whale is told", p.Text, "刚好.mov", "folder_request")

		// The next message has nothing with it.
		w.Say(id, "好了吗")
		lacks(t, "the next message", w.Dsh.Chat(id)[1].Text, "多一点.mov")
	})
}

// inbox is where the app puts its copies of what the user attached.
func inbox(w *enginetest.World, id int64) string {
	return filepath.Join(whaleNow(w, id).Dir, engine.InboxDir)
}

// A file that was not copied is one the user has open as they write: the whale
// is told where it is, to change it there. Of a picture it gets the picture too.
func TestAFileTheUserLooksAtGoesAlongByItsPath(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for _, f := range []struct {
			name, mime string
			uploaded   bool
		}{{"灯笼.html", "text/html", false}, {"封面.png", "image/png", true}} {
			path := "/a/" + f.name
			_, err := w.Send(ctx, id, engine.Outgoing{Key: f.name, Text: "标题大一点", Attachments: []engine.Attachment{{Path: path, Name: f.name, MIME: f.mime, Size: 9}}})
			w.Must(err)
			w.Sleep(time.Minute)
			all := w.Dsh.Chat(id)
			p := all[len(all)-1]
			if up := len(p.Attachments) == 1; up != f.uploaded {
				t.Errorf("%s: dsh was to upload %+v", f.name, p.Attachments)
			}
			contains(t, "what the whale is told", p.Text, "looking at", "\n- file: "+path+"\n")
			lacks(t, "what the whale is told", p.Text, "not uploaded")
		}
		w.Say(id, "好了吗")
		all := w.Dsh.Chat(id)
		lacks(t, "the next message", all[len(all)-1].Text, "封面.png")
	})
}

func TestAWhaleBeginsWithAFolder(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		dir := real(t)
		made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Attach: func(string) ([]engine.Attachment, error) {
			return []engine.Attachment{{Name: "发票", Path: dir, MIME: engine.FolderMIME}}, nil
		}})
		w.Must(err)
		w.Sleep(3 * time.Second)
		if made.Name != "发票" || len(made.Folders) != 0 {
			t.Errorf("made %+v", made)
		}
		contains(t, "what the whale is told", w.Dsh.Chat(made.ID)[0].Text, "\n- folder: "+dir+"\n")
	})
}

// What a whale has made may be handed on to another. Nothing else of the
// application may.
func TestTheApplicationsOwnThingsAreKnown(t *testing.T) {
	records := real(t)
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := whaleNow(w, id).Dir
		w.Must(os.MkdirAll(filepath.Join(w.Dir, "skills", "周报"), 0o700))
		w.Must(os.WriteFile(filepath.Join(records, "mywhale.db"), []byte("x"), 0o600))
		w.Must(os.WriteFile(filepath.Join(mine, "周报.md"), []byte("x"), 0o600))
		link := filepath.Join(t.TempDir(), "桌面上的替身")
		w.Must(os.Symlink(records, link))
		for path, want := range map[string]bool{
			records: true, filepath.Join(records, "mywhale.db"): true, filepath.Dir(records): false, filepath.Join(w.Dir, "skills", "周报"): true, w.Dir: true,
			filepath.Join(w.Dir, "whales"): true, mine: true, link: true, filepath.Join(link, "mywhale.db"): true,
			filepath.Join(mine, "周报.md"): false, real(t): false,
		} {
			if got := w.Private(path); got != want {
				t.Errorf("%s: %v, want %v", path, got, want)
			}
		}
	}, func(c *engine.Config) { c.Records = records })
}
