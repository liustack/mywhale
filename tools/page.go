package tools

import (
	"cmp"
	"context"
	"fmt"
	"strings"
)

func (s *Server) addPageTools() {
	addSeen(s, OnDemand, "page_check",
		"Use after you made or changed a web page, an animation, 3D or anything to play with in HTML, before you hand it over: it opens the page and shows you a picture.\n"+
			"You are told what goes wrong in it: errors nobody caught, with file and line, what it wanted from the network, and files it asked for and did not get. "+
			"The page has no network here, and none where the user looks at it in the app, so whatever it needs has to be in the file or next to it, in its folder. "+
			"The picture is of the first second, 1280 by 800. Look at it yourself: that there are no errors does not say that it looks right.",
		object(props{
			"path":    str("Absolute path of the .html file.", MaxPath),
			"task_id": taskArg(),
		}, "path"),
		func(ctx context.Context, c Caller, a struct {
			Path string `json:"path"`
			inTask
		}) (string, []byte, error) {
			var v check
			v.path("path", &a.Path, true)
			if v.err != nil {
				return "", nil, v.err
			}
			p, err := s.cfg.Backend.CheckPage(ctx, c, a.Path)
			if err != nil {
				return "", nil, err
			}
			return checked(p), p.Picture, nil
		})
}

func (p PageLook) problems() string {
	var b strings.Builder
	for _, e := range p.Errors {
		at := cmp.Or(e.File, "somewhere in the page")
		if e.Line > 0 {
			at += fmt.Sprintf(", line %d", e.Line)
		}
		fmt.Fprintf(&b, "\n- %s: %s. Nothing caught this. Fix it there.", at, strings.TrimSuffix(e.Text, "."))
	}
	for _, n := range p.Network {
		fmt.Fprintf(&b, "\n- It wants %s from the network, which it does not get. Put what it needs into the file, or save it in the folder of the page and point to it there.", n)
	}
	for _, m := range p.Missing {
		fmt.Fprintf(&b, "\n- It asks for the file %s and does not get it. Save it in the folder of the page under that very name, or put what is in it into the page. fetch cannot read files, write such data into a script.", m)
	}
	return b.String()
}

const unseen = "That says neither that it works nor that it does not, so do not say that it was checked."

// beside reminds of what the files next to a page mean for the user. That is no
// fault: here the page works.
func (p PageLook) beside() string {
	if !p.Beside {
		return ""
	}
	return " It uses files that lie next to it, so it may be empty for the user when he sends it on alone or opens it with a double click, as browsers do not import scripts from the disk. If he may do either, put everything into one file with the terminal command mywhale page build."
}

// checked says what came of page_check.
func checked(p PageLook) string {
	if p.Unseen != "" {
		return "The page was not seen this time: " + p.Unseen + " " + unseen
	}
	if bad := p.problems(); bad != "" {
		return "The page has problems. Fix them and check it again:" + bad + strings.Replace(p.beside(), " ", "\n", 1)
	}
	if p.Blank {
		return "No errors, but the picture is all of one colour. Unless that is meant, find out why: what is there may come only later or after a click, lie outside of the window, or have the colour of the background." + p.beside()
	}
	return "No errors, nothing missing, and nothing wanted from the network." + p.beside() + " Look at the picture. Unless it shows the page broken or not what the user asked for, it is ready: if the user is to get it, hand it over with present now, as a path in your answer is not enough. " +
		"What could look better, change afterwards and hand it over again. What a drag, a click or a later second does is not in the picture, and the browser does not open files of this computer: for that, read your code."
}

// presented says what came of the pages among files that were handed over.
func presented(pages []PageLook) string {
	var b strings.Builder
	for _, p := range pages {
		bad := p.problems()
		switch {
		case p.Unseen != "":
			fmt.Fprintf(&b, "\nThe app did not get to see %s: %s %s", p.Path, p.Unseen, unseen)
		case bad != "":
			fmt.Fprintf(&b, "\nThe app opened %s, and it has problems. Fix them and hand it over again:%s", p.Path, bad)
		case p.Blank:
			fmt.Fprintf(&b, "\nThe app opened %s: no errors, but all of it is one colour. Unless that is meant, look into it with page_check.%s", p.Path, p.beside())
		default:
			fmt.Fprintf(&b, "\nThe app opened %s: no errors.%s", p.Path, p.beside())
		}
	}
	return b.String()
}

// PagesFirst keeps a long task open: the web pages it changed have problems that
// it has not been told of yet.
type PagesFirst []PageLook

func (p PagesFirst) Error() string { return fmt.Sprintf("tools: %d pages to fix first", len(p)) }

func (p PagesFirst) text(taskID int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task #%d is not closed. The app opened the web pages this task changed, and they have problems. Fix them, then call task_finish again:", taskID)
	for _, page := range p {
		fmt.Fprintf(&b, "\n%s:%s", page.Path, page.problems())
	}
	return b.String()
}
