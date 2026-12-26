package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	mit = "MIT License\n\nCopyright (c) 2020 Somebody\n\nPermission is hereby granted, free of charge, to any\nperson obtaining a copy of this software"
	gpl = "                    GNU GENERAL PUBLIC LICENSE\n                       Version 3, 29 June 2007\n\n Everyone is permitted to copy"
)

// parted lays out one part with these files, of which the given folders are used.
func parted(t *testing.T, name string, files map[string]string, used ...string) *part {
	t.Helper()
	p := &part{name: name, version: "v1.0.0", root: t.TempDir(), dirs: map[string]bool{}}
	for path, text := range files {
		path = filepath.Join(p.root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range append(used, ".") {
		p.dirs[filepath.Join(p.root, dir)] = true
	}
	return p
}

func texted(parts ...*part) (string, error) {
	all := map[string]*part{}
	for _, p := range parts {
		all[p.name] = p
	}
	return acknowledge(all, map[string]string{"test/excused": "Public domain, its author says so on his page."})
}

func TestEveryLicenseOfWhatIsUsedIsInTheText(t *testing.T) {
	text, err := texted(
		parted(t, "test/one", map[string]string{
			"LICENSE": mit + " one", "license.go": "package one", "inner/words/LICENSE-WORDS": mit + " words", "inner/words/w.go": "",
			"unused/LICENSE": mit + " unused", "PATENTS": "patents of one",
			"NOTICE.md": "The License of `c/x.c` is of others, see [c/COPYRIGHT](c/COPYRIGHT), `NOTICE.txt` and [t/testdata/LICENSE](t/testdata/LICENSE)", "c/COPYRIGHT": "the others", "t/testdata/LICENSE": mit + " testdata",
		}, "inner/words"),
		parted(t, "test/two", map[string]string{"COPYING": mit + " same"}),
		parted(t, "test/three", map[string]string{"LICENCE.txt": mit + " same"}),
		parted(t, "test/excused", map[string]string{"a.go": ""}),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"test/one v1.0.0\n", "software one\n", "software words\n", "patents of one", "the others", "test/three v1.0.0\ntest/two v1.0.0\n", "Public domain, its author"} {
		if strings.Count(text, want) != 1 {
			t.Errorf("%q is in the text %d times:\n%s", want, strings.Count(text, want), text)
		}
	}
	for _, no := range []string{"unused", "software testdata", "package one", os.TempDir()} {
		if strings.Contains(text, no) {
			t.Errorf("%q is in the text:\n%s", no, text)
		}
	}
}

// Leaving one out without a word would be the worst.
func TestAPartThatMayNotGoIntoTheAppIsNamed(t *testing.T) {
	good := parted(t, "test/good", map[string]string{"LICENSE": mit})
	for _, c := range []struct {
		name  string
		files map[string]string
		used  string
		want  string
	}{
		{"nothing", map[string]string{"README.md": "MIT"}, ".", "has no license file"},
		{"only a notice", map[string]string{"NOTICE": "by somebody"}, ".", "has no license file"},
		{"only below", map[string]string{"b/LICENSE": mit}, "b", "has no license file"},
		{"GPL", map[string]string{"LICENSE": gpl}, ".", "GNU GENERAL PUBLIC LICENSE"},
		{"AGPL", map[string]string{"COPYING": "GNU AFFERO GENERAL PUBLIC LICENSE\nVersion 3"}, ".", "GNU AFFERO"},
		{"LGPL", map[string]string{"LICENSE": "# GNU Lesser General Public License, version 2.1\n"}, ".", "GNU Lesser"},
		{"SSPL", map[string]string{"LICENSE": "Server Side Public License\nVERSION 1"}, ".", "Server Side"},
		{"BUSL", map[string]string{"LICENSE": "Business Source License 1.1"}, ".", "Business Source"},
		{"GPL below MIT", map[string]string{"LICENSE": mit, "deep/in/LICENSE": gpl}, "deep/in", "GNU GENERAL"},
		{"both in one", map[string]string{"LICENSE": mit + "\n\n---\n\n" + gpl}, ".", "GNU GENERAL"},
		{"said in words", map[string]string{"LICENSE": "You can redistribute it under the terms of the GNU\nGeneral Public License"}, ".", "GNU General"},
		{"said by its short name", map[string]string{"LICENSE": mit + "\nSPDX-License-Identifier: AGPL-3.0-only"}, ".", "AGPL-3.0-only"},
		{"unknown", map[string]string{"LICENSE": "All rights reserved."}, ".", "does not know"},
	} {
		text, err := texted(good, parted(t, "test/bad", c.files, c.used))
		if err == nil || text != "" || !strings.Contains(err.Error(), "test/bad v1.0.0") || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "test/good") {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

func TestALibraryIsInAFolderWithItsLicense(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "loose.js"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := inFolder(map[string]*part{}, folder); err == nil || !strings.Contains(err.Error(), "loose.js") {
		t.Errorf("a loose file: %v", err)
	}
}
