// Package toolname says what the tools of the application are called in dsh. dsh
// puts the name of the server in front of each, and we have two servers, so
// whoever has to tell our tools from those of others asks here.
package toolname

import "strings"

// Our tool servers, by their names in dsh.
const (
	// Standing has the tools that are in front of the model all the time.
	Standing = "mywhale"
	// Kit has those the model loads when it needs them.
	Kit = "mywhale-kit"
)

// Browser is the connector the application has a browser in. Its tools are loaded
// like those of Kit, though they are not ours.
const Browser = "browser"

// Load is the tool dsh adds to Kit and to Browser, which loads the others.
const Load = "load_tools"

// In gives a tool of a server the name it has in dsh.
func In(server, tool string) string { return "mcp__" + server + "__" + tool }

// Reserved says whether a server of somebody else would be taken for ours.
func Reserved(server string) bool { return server == Standing || server == Kit }

// Ours tells whether a tool, by its name in dsh, is one of our servers', and
// gives the name it has there.
func Ours(name string) (tool string, ok bool) {
	for _, server := range []string{Standing, Kit} {
		if tool, ok := strings.CutPrefix(name, In(server, "")); ok {
			return tool, true
		}
	}
	return "", false
}

// Loads says that a tool, by its name in dsh, only loads others. It does nothing
// that anybody has to hear of.
func Loads(name string) bool { return name == In(Kit, Load) || name == In(Browser, Load) }
