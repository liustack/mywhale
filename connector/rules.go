package connector

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Act is what the user is asked to agree to in the browser.
type Act string

const (
	// ActSite is to do things on a site at all: write in fields, choose, follow
	// links. One yes is good for the job the whale is at, see RelayConfig.Agreed. All
	// the others are asked about each time.
	ActSite    Act = "site"
	ActClick   Act = "click"   // a button, see Page.Words
	ActSend    Act = "send"    // to write Words and press Enter
	ActKey     Act = "key"     // to press the key Words where that can set something off
	ActDialog  Act = "dialog"  // to answer a box that says Words
	ActUnknown Act = "unknown" // nobody can tell what it will do
	ActTool    Act = "tool"    // to use a tool that only looks, and that the user wants to be asked about
)

// looks are the tools of the browser that only look at pages or get to one. The
// server calls some of them otherwise, since a page is told of them.
var looks = []string{
	"browser_navigate", "browser_navigate_back", "browser_tabs", "browser_close", "browser_resize", "browser_emulate_media", "browser_wait_for",
	"browser_snapshot", "browser_take_screenshot", "browser_find", "browser_console_messages", "browser_network_requests", "browser_network_request",
}

// kind is what a control is for.
type kind int

const (
	kindUnknown kind = iota
	kindButton
	kindLink  // leads to another page
	kindField // to write in
	kindPick  // to choose something, which is sent only later
)

var (
	fieldTypes  = []string{"", "text", "search", "email", "url", "tel", "number", "password", "date", "time", "datetime-local", "month", "week"}
	pickTypes   = []string{"checkbox", "radio", "range", "color"}
	buttonTypes = []string{"submit", "button", "image", "reset"}
	fieldRoles  = []string{"textbox", "searchbox", "combobox", "spinbutton"}
	pickRoles   = []string{"checkbox", "radio", "slider", "tab", "option", "treeitem"}
)

// kindOf goes by what the page is made of. Whatever is not known for sure is
// unknown, and so asked about.
func kindOf(c Control) kind {
	attr := func(name string) string { return strings.ToLower(strings.TrimSpace(c.Attrs[name])) }
	role, _, _ := strings.Cut(attr("role"), " ")
	as := func(k kind, roles ...string) kind {
		switch {
		case role == "" || slices.Contains(roles, role):
			return k
		case role == "button":
			return kindButton
		}
		return kindUnknown
	}
	switch c.Tag {
	case "button":
		return kindButton
	case "input":
		switch t := attr("type"); {
		case slices.Contains(buttonTypes, t):
			return kindButton
		case role == "button": // it says two things at once
			return kindUnknown
		case slices.Contains(fieldTypes, t):
			return as(kindField, fieldRoles...)
		case slices.Contains(pickTypes, t):
			return as(kindPick, pickRoles...)
		}
	case "textarea":
		return as(kindField, fieldRoles...)
	case "select", "option":
		return as(kindPick, "combobox", "listbox", "option")
	case "summary":
		return as(kindPick)
	case "a", "area":
		if role != "" && role != "link" {
			return as(kindUnknown)
		}
		if to := strings.TrimSpace(c.Attrs["href"]); to != "" && to != "#" {
			u, err := url.Parse(to)
			if err == nil && (u.Scheme == "" || u.Scheme == "http" || u.Scheme == "https") {
				return kindLink
			}
		}
	case "other":
		switch editable, is := c.Attrs["contenteditable"]; {
		case role == "button":
			return kindButton
		case slices.Contains(pickRoles, role):
			return kindPick
		case slices.Contains(fieldRoles, role), role == "" && is && !strings.EqualFold(editable, "false"):
			return kindField
		}
	}
	return kindUnknown
}

// where is the site a control is on, which may be a frame of somebody else in the
// page.
func (now Reading) where(c Control) string {
	if at := site(c.Frame); at != "" {
		return at
	}
	return site(now.URL)
}

// asks says what the user has to agree to before a call that is no look, nil when it
// is nothing. about are the controls it names.
func (now Reading) asks(k Call, about int) *Page {
	var a struct {
		Text, Key      string
		Submit, Slowly bool
	}
	need := Page{Site: site(now.URL), Act: ActUnknown}
	if json.Unmarshal(k.Args, &a) != nil {
		return &need
	}
	if now.Dialog != "" {
		if k.Tool != "browser_handle_dialog" {
			return nil // Playwright does nothing before it is answered
		}
		need.Act = ActDialog
		_, need.Words, _ = strings.Cut(now.Dialog, `dialog with message "`)
		return &need
	}
	if k.Tool == "browser_handle_dialog" {
		return nil // there is none
	}
	if k.Tool == "browser_press_key" {
		return now.asksKey(a.Key)
	}
	if about == 0 || len(now.Controls) != about {
		return &need
	}
	one := now.Controls[0]
	need.Site, need.Words = now.where(one), one.Words
	is := kindOf(one)
	switch k.Tool {
	case "browser_hover":
		need.Act = ActSite
	case "browser_click":
		switch is {
		case kindButton:
			need.Act = ActClick
		case kindLink, kindField, kindPick:
			need.Act = ActSite
		}
	case "browser_type":
		switch {
		case is != kindField:
		case a.Submit || a.Slowly && strings.ContainsAny(a.Text, "\r\n"):
			need.Act, need.Words = ActSend, a.Text
		default:
			need.Act = ActSite
		}
	case "browser_select_option":
		if is == kindPick || is == kindField {
			need.Act = ActSite
		}
	case "browser_fill_form":
		need.Act = ActSite
		for _, c := range now.Controls {
			if is := kindOf(c); is != kindField && is != kindPick || now.where(c) != need.Site {
				need.Act, need.Words = ActUnknown, ""
			}
		}
	default:
		need.Words = ""
	}
	if need.Act == ActSite {
		need.Words = ""
	}
	return &need
}

var (
	scrollKeys = []string{"PageDown", "PageUp", "Home", "End", "ArrowDown", "ArrowUp", "ArrowLeft", "ArrowRight"}
	moveKeys   = []string{"Tab", "Shift+Tab", "Escape"}
	wipeKeys   = []string{"Backspace", "Delete"}
)

// asksKey is asks for a key. Enter and Space press buttons, and where there is
// nothing to write in, a letter is a command to many pages.
func (now Reading) asksKey(key string) *Page {
	need := Page{Site: site(now.URL), Act: ActKey, Words: key}
	if now.Focus != nil {
		need.Site = now.where(*now.Focus)
	}
	writes := now.Focus != nil && kindOf(*now.Focus) == kindField
	letter := utf8.RuneCountInString(key) == 1 && strings.TrimSpace(key) != ""
	switch {
	case slices.Contains(scrollKeys, key) && now.Focus == nil:
		return nil
	case slices.Contains(scrollKeys, key), slices.Contains(moveKeys, key), writes && (letter || slices.Contains(wipeKeys, key)):
		need.Act, need.Words = ActSite, ""
	}
	return &need
}

// webPage is an address of the web, written out or the way people type it.
var webPage = regexp.MustCompile(`(?i)^(https?://\S|about:blank$|(localhost|[^\s:/?#]+\.[^\s:/?#]+)(:\d+)?([/?#]|$))`)

var (
	errAddress = errors.New("Only pages of the web can be opened, by an address with http or https. Nothing was opened.")
	// errFile is for a page of this computer, most often one the whale made.
	errFile = errors.New("Only pages of the web can be opened, by an address with http or https. Nothing was opened. Look at a web page of this computer with page_check, which shows you a picture of it, and not in the browser, not even served from this computer. Hand it over with present.")
)

// aFile is an address of a file of this computer.
var aFile = regexp.MustCompile(`(?i)^\s*file:`)

// leads refuses a call that would open anything but a page of the web.
func leads(k Call) error {
	var a struct{ URL *string }
	if err := json.Unmarshal(k.Args, &a); err != nil {
		return errAddress
	}
	switch {
	case a.URL != nil && aFile.MatchString(*a.URL):
		return errFile
	case k.Tool == "browser_navigate" && a.URL == nil || a.URL != nil && !webPage.MatchString(*a.URL):
		return errAddress
	}
	return nil
}
