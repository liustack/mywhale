// Command licenses writes the licenses of everything in the app that others made
// into one text. release/release.sh runs it.
//
//	licenses -out file -libraries folder ... program=package ...
//
// A program is one that was just built, a package the folder of its source. What
// is in it is read from the program, not from a list somebody keeps. It stops and
// names the part when a license is missing, is not one it knows, or asks for more
// than being named.
package main

import (
	"bytes"
	"cmp"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// excused are the parts that go into the app although their license can't be read
// here, each with the reason, which is printed in the text. Somebody has looked at
// every one of them.
var excused = map[string]string{}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("licenses", flag.ContinueOnError)
	file := fs.String("out", "", "file to write")
	var libraries []string
	fs.Func("libraries", "folder with a folder for each library that is no Go module, may be given again", func(folder string) error {
		libraries = append(libraries, folder)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *file == "" || fs.NArg() == 0 {
		return errors.New("say -out and at least one program=package")
	}
	parts := map[string]*part{}
	for _, arg := range fs.Args() {
		program, source, ok := strings.Cut(arg, "=")
		if !ok {
			return fmt.Errorf("%q is not program=package", arg)
		}
		if err := inProgram(parts, program, source); err != nil {
			return err
		}
	}
	modules := len(parts) - 1 // the other one is Go
	for _, folder := range libraries {
		if err := inFolder(parts, folder); err != nil {
			return err
		}
	}
	text, err := acknowledge(parts, excused)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*file, []byte(text), 0o644); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Licenses: Go, %d modules, %d besides.\n", modules, len(parts)-1-modules)
	return err
}

// part is something others made.
type part struct {
	name, version string
	root          string
	dirs          map[string]bool // the folders in root that are used
}

func (p *part) String() string { return strings.TrimSpace(p.name + " " + p.version) }

// inProgram adds the Go modules that are in a program, and Go itself. What was
// built is asked for again with the settings written down in the program, and has to
// come out the same.
func inProgram(parts map[string]*part, program, source string) error {
	info, err := buildinfo.ReadFile(program)
	if err != nil {
		return err
	}
	env, tags := os.Environ(), ""
	for _, s := range info.Settings {
		switch s.Key {
		case "GOOS", "GOARCH", "CGO_ENABLED":
			env = append(env, s.Key+"="+s.Value)
		case "-tags":
			tags = s.Value
		}
	}
	command := func(args ...string) ([]byte, error) {
		cmd := exec.Command("go", args...)
		cmd.Dir, cmd.Env, cmd.Stderr = source, env, os.Stderr
		return cmd.Output()
	}
	root, err := command("env", "GOROOT")
	if err != nil {
		return err
	}
	goroot := strings.TrimSpace(string(root))
	parts["Go"] = &part{name: "Go", version: strings.TrimPrefix(info.GoVersion, "go"), root: goroot, dirs: map[string]bool{goroot: true}}

	listed, err := command("list", "-deps", "-tags", tags, "-json=Dir,Module", ".")
	if err != nil {
		return err
	}
	for d := json.NewDecoder(bytes.NewReader(listed)); d.More(); {
		var p struct {
			Dir    string
			Module *struct {
				Path, Version, Dir string
				Main               bool
			}
		}
		if err := d.Decode(&p); err != nil {
			return err
		}
		m := p.Module
		if m == nil || m.Main {
			continue
		}
		if parts[m.Path] == nil {
			parts[m.Path] = &part{name: m.Path, version: m.Version, root: m.Dir, dirs: map[string]bool{}}
		}
		parts[m.Path].dirs[p.Dir] = true
	}
	for _, m := range info.Deps {
		if parts[m.Path] == nil {
			return fmt.Errorf("%s holds %s, which its source does not lead to. Was it built from %s?", program, m.Path, source)
		}
	}
	return nil
}

// inFolder adds the libraries that are no Go modules, each in a folder of its own.
func inFolder(parts map[string]*part, folder string) error {
	all, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, e := range all {
		root := filepath.Join(folder, e.Name())
		if !e.IsDir() {
			return fmt.Errorf("%s is not in a folder with its license", root)
		}
		p := &part{name: e.Name(), root: root, dirs: map[string]bool{}}
		if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				p.dirs[path] = true
			}
			return err
		}); err != nil {
			return err
		}
		parts[e.Name()] = p
	}
	return nil
}

var (
	license = regexp.MustCompile(`(?i)^((mit|bsd|apache)-)?(un)?licen[cs]e|^copying`)
	beside  = regexp.MustCompile(`(?i)^(notice|patents|copyright)`)
	source  = regexp.MustCompile(`(?i)\.(go|c|h|s|js|ts|py|sh|json|ya?ml|html)$`)
	linked  = regexp.MustCompile("[\\w./-]+")
)

// texts are the license files that cover what is used of a part, by their path in it:
// those in the folders used and in every folder above them, and those in other folders
// that a notice points to.
func (p *part) texts() (map[string]string, error) {
	out := map[string]string{}
	read := func(path string) error {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(p.root, path)
		out[rel] = strings.TrimRight(strings.TrimLeft(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), " \t\n")
		return err
	}
	bare := ""
	for _, dir := range slices.Sorted(maps.Keys(p.dirs)) {
		covered := false
		for at := dir; ; at = filepath.Dir(at) {
			files, err := os.ReadDir(at)
			if err != nil {
				return nil, err
			}
			for _, f := range files {
				is := license.MatchString(f.Name())
				if !f.Type().IsRegular() || source.MatchString(f.Name()) || !is && !beside.MatchString(f.Name()) {
					continue
				}
				if err := read(filepath.Join(at, f.Name())); err != nil {
					return nil, err
				}
				covered = covered || is
			}
			if at == p.root {
				break
			}
			if at == filepath.Dir(at) {
				return nil, fmt.Errorf("%s uses %s, which is not in %s", p, dir, p.root)
			}
		}
		if !covered && bare == "" {
			bare = dir
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(out)) {
		if !strings.HasPrefix(strings.ToLower(filepath.Base(rel)), "notice") {
			continue
		}
		for _, to := range linked.FindAllString(out[rel], -1) {
			name := filepath.Base(to)
			if !strings.Contains(to, "/") || !filepath.IsLocal(to) || !license.MatchString(name) && !beside.MatchString(name) || strings.Contains(to, "testdata/") {
				continue
			}
			path := filepath.Join(p.root, filepath.Dir(rel), to)
			if at, err := os.Stat(path); err != nil || !at.Mode().IsRegular() {
				continue // a word, not a file
			}
			if err := read(path); err != nil {
				return nil, err
			}
		}
	}
	if bare != "" {
		return out, fmt.Errorf("%s has no license file for %s", p, bare)
	}
	return out, nil
}

// The first words that only one license has, with the spaces made one.
var free = []string{
	"permission is hereby granted, free of charge, to any person obtaining", // MIT
	"permission to use, copy, modify, and distribute this software for any", // ISC
	"permission to use, copy, modify, and/or distribute this software for any",
	"redistribution and use in source and binary forms, with or without modification", // BSD
	"apache license version 2.0",
	"unicode license v3",
	"this is free and unencumbered software released into the public domain",
	"this software is provided 'as-is', without any express or implied warranty", // zlib
}

var (
	title = regexp.MustCompile(`(?im)^[\s#*=>"“]*(?:the )?(gnu (?:affero |lesser |library )?general public license|server side public license|business source license|elastic license|commons clause)\b.{0,40}$`)
	terms = regexp.MustCompile(`(?i)under the terms of (?:version \S+ of )?the (gnu (?:affero |lesser |library )?general public license)|spdx-license-identifier: ?((?:a|l)?gpl\S*|sspl\S*|busl\S*)`)
)

// asksMore names the license of a text that asks for more than being named, if it is
// one of those.
func asksMore(text string) string {
	for _, found := range [][]string{title.FindStringSubmatch(text), terms.FindStringSubmatch(flat(text))} {
		if found != nil {
			return strings.Join(strings.Fields(cmp.Or(found[1:]...)), " ")
		}
	}
	return ""
}

func isFree(text string) bool {
	low := strings.ToLower(flat(text))
	return slices.ContainsFunc(free, func(words string) bool { return strings.Contains(low, words) })
}

func flat(text string) string { return strings.Join(strings.Fields(text), " ") }

// acknowledge puts the licenses of all parts into one text. Everything wrong is said
// at once.
func acknowledge(parts map[string]*part, excused map[string]string) (string, error) {
	type section struct {
		names []string
		text  string
	}
	var sections []*section
	same := map[string]*section{}
	var wrong []error
	for _, key := range slices.SortedFunc(maps.Keys(parts), func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	}) {
		p := parts[key]
		files, err := p.texts()
		why := excused[key]
		if err != nil && (why == "" || files == nil) {
			wrong = append(wrong, err)
			continue
		}
		var text strings.Builder
		if why != "" {
			text.WriteString(why + "\n\n")
		}
		names := slices.SortedFunc(maps.Keys(files), func(a, b string) int {
			depth := func(s string) int { return strings.Count(s, string(filepath.Separator)) }
			return cmp.Or(cmp.Compare(depth(a), depth(b)), cmp.Compare(a, b))
		})
		for _, name := range names {
			at := filepath.Join(p.root, name)
			if by := asksMore(files[name]); why == "" && by != "" {
				wrong = append(wrong, fmt.Errorf("%s is under the %s (%s)", p, by, at))
			} else if why == "" && license.MatchString(filepath.Base(name)) && !isFree(files[name]) { // a notice only says who made what
				wrong = append(wrong, fmt.Errorf("%s has a license this program does not know (%s)", p, at))
			}
			if len(names) > 1 {
				text.WriteString("[" + filepath.ToSlash(name) + "]\n\n")
			}
			text.WriteString(files[name] + "\n\n")
		}
		s := same[text.String()]
		if s == nil {
			s = &section{text: text.String()}
			same[s.text] = s
			sections = append(sections, s)
		}
		s.names = append(s.names, p.String())
	}
	if len(wrong) > 0 {
		return "", fmt.Errorf("%w\nTake it out, or if it may stay, write it with the reason into excused in release/licenses/main.go", errors.Join(wrong...))
	}
	var out strings.Builder
	out.WriteString("mywhale is built with the work of others. Each part below stays under its own license.\n\n")
	for _, s := range sections {
		out.WriteString(strings.Repeat("=", 72) + "\n" + strings.Join(s.names, "\n") + "\n" + strings.Repeat("=", 72) + "\n\n" + s.text)
	}
	return strings.TrimRight(out.String(), "\n") + "\n", nil
}
