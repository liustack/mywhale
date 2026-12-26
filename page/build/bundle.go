package build

import (
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

const (
	inPage   = "page"                // the namespace of the modules in the page itself
	inline   = "mywhale-in-page:"    // imports one of them, by its number
	noExport = "import-is-undefined" // the warning for THREE.Something that there is not
)

// join makes one module of all modules of the page. They run in the order they
// are in, after the page is read, as a browser runs them. The names are kept and
// the lines too, so that an error in the page can be traced back.
func (b *builder) join() []byte {
	var all strings.Builder
	for i, m := range b.modules {
		spec := inline + strconv.Itoa(i)
		if m.file != "" {
			spec = m.file
			if _, err := os.Stat(m.file); err != nil {
				b.problem(m.line, "%s %s.", b.rel(m.file), why(err))
				return nil
			}
		}
		fmt.Fprintf(&all, "import %s;\n", strconv.Quote(spec))
	}
	js, css := b.bundle(api.LoaderJS, all.String(), b.name, b.dir)
	out := "<script type=\"module\">\n" + js + "</script>"
	if css != "" { // that a script imports
		out = "<style>\n" + css + "</style>" + out
	}
	return []byte(out)
}

// css puts what a style sheet uses into it. The file is where it is from, line
// is where it begins there.
func (b *builder) css(text, file string, line int) string {
	file = from(b.dir, file)
	_, css := b.bundle(api.LoaderCSS, lines(line)+text, path.Base(file), path.Dir(file))
	return css
}

// lines keeps the count of the lines of a page in a part of it.
func lines(first int) string { return strings.Repeat("\n", first-1) }

func options(entry *api.StdinOptions, plugin func(api.PluginBuild)) api.BuildOptions {
	return api.BuildOptions{
		Stdin: entry, Bundle: true, Write: false, Outdir: "/", Platform: api.PlatformBrowser, Format: api.FormatESModule,
		Charset: api.CharsetUTF8, LegalComments: api.LegalCommentsInline, LogLevel: api.LogLevelSilent,
		Plugins: []api.Plugin{{Name: "mywhale", Setup: plugin}},
	}
}

const all = ".*"

func (b *builder) bundle(kind api.Loader, text, name, dir string) (js, css string) {
	o := options(&api.StdinOptions{Contents: text, Loader: kind, Sourcefile: name, ResolveDir: dir}, func(p api.PluginBuild) {
		p.OnResolve(api.OnResolveOptions{Filter: all}, b.find)
		p.OnLoad(api.OnLoadOptions{Filter: all, Namespace: three}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
			code, err := libraries.ReadFile(path.Join("lib", three, a.Path))
			text := string(code)
			return api.OnLoadResult{Contents: &text, Loader: api.LoaderJS}, err
		})
		p.OnLoad(api.OnLoadOptions{Filter: all, Namespace: inPage}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
			m := b.modules[a.PluginData.(int)]
			b.scan(m.text, b.name, b.dir, m.line, true)
			text := lines(m.line) + m.text
			return api.OnLoadResult{Contents: &text, Loader: api.LoaderJS, ResolveDir: b.dir}, nil
		})
		p.OnLoad(api.OnLoadOptions{Filter: all, Namespace: "file"}, b.load)
	})
	o.AbsWorkingDir = b.dir
	out := api.Build(o)
	for _, m := range out.Errors {
		b.problems = add(b.problems, b.told(m))
	}
	for _, m := range out.Warnings {
		if m.ID == noExport {
			b.problems = add(b.problems, b.told(m))
		}
	}
	for _, f := range out.OutputFiles {
		if strings.HasSuffix(f.Path, ".css") {
			css = string(f.Contents)
		} else {
			js = string(f.Contents)
		}
	}
	return js, css
}

// told gives what esbuild says of a script or a style sheet, at its line in the
// file of the whale.
func (b *builder) told(m api.Message) Problem {
	text := strings.ReplaceAll(m.Text, `"`+three+":three.module.js", `"`+three)
	p := Problem{File: b.name, Text: strings.TrimSuffix(text, ".") + "."}
	if at := m.Location; at != nil {
		p.Line = at.Line
		if at.File != "" && !strings.HasPrefix(at.File, inPage+":") {
			p.File = at.File
		}
	}
	return p
}

func wrong(text string, args ...any) (api.OnResolveResult, error) {
	return api.OnResolveResult{Errors: []api.Message{{Text: fmt.Sprintf(text, args...)}}}, nil
}

// find says where something that is imported, or used by a style sheet, comes
// from.
func (b *builder) find(a api.OnResolveArgs) (api.OnResolveResult, error) {
	if n, ok := strings.CutPrefix(a.Path, inline); ok {
		i, err := strconv.Atoi(n)
		if err != nil || i >= len(b.modules) {
			return wrong("%s is not there", a.Path)
		}
		// The number keeps apart two that begin in one line.
		return api.OnResolveResult{Path: fmt.Sprintf("%s:%d (script %d)", b.name, b.modules[i].line, i+1), Namespace: inPage, PluginData: i}, nil
	}
	if a.Namespace == three && strings.HasPrefix(a.Path, ".") {
		return api.OnResolveResult{Path: path.Join(path.Dir(a.Importer), a.Path), Namespace: three, SideEffects: api.SideEffectsFalse}, nil
	}
	styles := a.Kind == api.ResolveCSSURLToken || a.Kind == api.ResolveCSSImportRule
	at, name, _ := leads(a.Path)
	switch {
	case at == inside:
		return api.OnResolveResult{Path: a.Path, External: true}, nil
	case at == outside:
		return wrong("%s", onNetwork(a.Path))
	case !styles && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "/"):
		file, known := library(name)
		switch {
		case file != "":
			b.mu.Lock() // esbuild asks from many goroutines at once
			b.libs[three] = true
			b.mu.Unlock()
			return api.OnResolveResult{Path: file, Namespace: three, SideEffects: api.SideEffectsFalse}, nil
		case known:
			return wrong("%s does not come along. Of three.js there are: three, %s", name, addonNames())
		}
		return wrong(`%s does not come along, only three does. If it is a file of yours, write "./%s". Otherwise save it next to the page as a module and import it from there, or do without it`, name, name)
	}
	file := from(a.ResolveDir, name)
	info, err := os.Stat(file)
	if err != nil && !styles {
		if _, err2 := os.Stat(file + ".js"); err2 == nil {
			file, err = file+".js", nil
		}
	}
	switch {
	case err != nil:
		return wrong("%s %s", a.Path, why(err))
	case info != nil && info.IsDir():
		return wrong("%s is a folder, name the file in it", a.Path)
	}
	if a.Kind == api.ResolveCSSURLToken {
		if assets[ext(file)] == "" {
			return wrong("%s is no kind of file that can be put into a page here", a.Path)
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return wrong("%s %s", a.Path, why(err))
		}
		return api.OnResolveResult{Path: dataURL(file, content), External: true}, nil
	}
	return api.OnResolveResult{Path: file, Namespace: "file"}, nil
}

// load reads a file of the whale.
func (b *builder) load(a api.OnLoadArgs) (api.OnLoadResult, error) {
	content, err := os.ReadFile(a.Path)
	if err != nil {
		return api.OnLoadResult{Errors: []api.Message{{Text: b.rel(a.Path) + " " + why(err)}}}, nil
	}
	text := string(content)
	out := api.OnLoadResult{Contents: &text, ResolveDir: path.Dir(a.Path)}
	switch kind := ext(a.Path); {
	case kind == ".js" || kind == ".mjs":
		out.Loader = api.LoaderJS
		b.scan(text, b.rel(a.Path), path.Dir(a.Path), 1, true)
	case kind == ".css":
		out.Loader = api.LoaderCSS
	case kind == ".json":
		out.Loader = api.LoaderJSON
	case texts[kind]:
		out.Loader = api.LoaderText
	case assets[kind] != "":
		// Not by the loader of esbuild for this, which does not always use base64 and
		// then loses the zeros in a file.
		text = strconv.Quote(dataURL(a.Path, content))
		out.Loader = api.LoaderJSON
	default:
		return api.OnLoadResult{Errors: []api.Message{{Text: b.rel(a.Path) + " is no kind of file that can be put into a page here. Scripts have to be plain JavaScript"}}}, nil
	}
	return out, nil
}

// ref is what a script or a style sheet still asks for.
type ref struct {
	line int
	ref  string
}

// importsOf gives what a script imports, and what is wrong with it as a script.
func importsOf(code string, module bool) (refs []ref, wrong []Problem) {
	return asks(code, api.LoaderJS, module)
}

// asks has esbuild read a script or a style sheet and tell what it asks for. It
// changes nothing.
func asks(text string, kind api.Loader, module bool) (refs []ref, wrong []Problem) {
	o := options(&api.StdinOptions{Contents: text, Loader: kind}, func(p api.PluginBuild) {
		p.OnResolve(api.OnResolveOptions{Filter: all}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
			if at, _, _ := leads(a.Path); at == inside || a.Kind == api.ResolveJSRequireCall {
				return api.OnResolveResult{Path: a.Path, External: true}, nil
			}
			return api.OnResolveResult{Errors: []api.Message{{Text: a.Path, Detail: ref{ref: a.Path}}}}, nil
		})
	})
	if !module {
		o.Format = api.FormatIIFE
	}
	for _, m := range api.Build(o).Errors {
		line := 0
		if m.Location != nil {
			line = m.Location.Line
		}
		if r, ok := m.Detail.(ref); ok {
			r.line = line
			refs = append(refs, r)
			continue
		}
		wrong = append(wrong, Problem{Line: line, Text: strings.TrimSuffix(m.Text, ".") + "."})
	}
	return refs, wrong
}
