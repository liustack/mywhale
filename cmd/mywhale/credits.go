package main

import (
	"os"
	"path/filepath"
)

// credits 是致谢那份文件，打包时由 release/licenses 写进应用里。没打包的没有，就是空的。
func credits() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return creditsFor(exe)
}

func creditsFor(exe string) string {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return ""
	}
	at := filepath.Join(filepath.Dir(real), "..", "Resources", "Acknowledgements.txt")
	if is, err := os.Stat(at); err != nil || !is.Mode().IsRegular() {
		return ""
	}
	return at
}
