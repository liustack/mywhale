package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Connectable are what OfferConnection takes.
var Connectable = []string{"calendar", "reminders", "computer"}

// Connection is how the calling whale stands to something of the user's computer.
type Connection string

const (
	// ConnectionOff: the user has not switched it on.
	ConnectionOff Connection = "off"
	// ConnectionLeftOut: it is on, and this whale is not among those who may use it.
	ConnectionLeftOut Connection = "left_out"
	// ConnectionBarred: it is on, and macOS does not allow it.
	ConnectionBarred Connection = "barred"
	// ConnectionOn: the whale has it, or gets it with the next message.
	ConnectionOn Connection = "on"
	// ConnectionNever: this computer cannot do it.
	ConnectionNever Connection = "never"
)

func (s *Server) addConnectTools() {
	add(s, OnDemand, "connector_offer",
		"Use when you need the calendar, the reminders or to click and type in apps of this Mac, and have no tool for it: the user gets a card that leads to the switch.\n"+
			"MyWhale can read and change the Calendar and Reminders apps, and control any other app as a person does, once the user has switched that on. Only the user can. "+
			"Do not look for another way, such as AppleScript or files of those apps.",
		object(props{
			"which": choice("What you need.", Connectable),
		}, "which"),
		func(ctx context.Context, c Caller, a struct {
			Which string `json:"which"`
		}) (string, error) {
			if !slices.Contains(Connectable, a.Which) {
				return "", refuse("which must be one of %s.", strings.Join(Connectable, ", "))
			}
			is, err := s.cfg.Backend.OfferConnection(ctx, c, a.Which)
			if err != nil {
				return "", err
			}
			return offered(a.Which, is), nil
		})
}

func offered(which string, is Connection) string {
	if which == "computer" {
		return offeredComputer(is)
	}
	switch is {
	case ConnectionOn:
		return fmt.Sprintf("That is on already. If you do not see tools whose names begin with mcp__mac-%s__, they come with the next message of the user: say so.", which)
	case ConnectionNever:
		return fmt.Sprintf("MyWhale cannot use the %s on this Mac. Tell the user, and go on without.", which)
	case ConnectionLeftOut:
		return fmt.Sprintf("The %s is on, but the user has not let you use it. You cannot change that. The user sees a card that leads to where they can. Say so in one short sentence, and stop there.", which)
	case ConnectionBarred:
		return fmt.Sprintf("The switch for the %s is on, but macOS does not allow it yet. The user sees a card that leads to where they can. Say so in one short sentence, and stop there.", which)
	}
	return fmt.Sprintf("MyWhale can use the %s, but this is switched off. You cannot switch it on. The user sees a card that leads to the switch. Say so in one short sentence, and stop there: you have the tools with the next message after it is on.", which)
}

func offeredComputer(is Connection) string {
	const card = "Say so in one short sentence, and stop there."
	switch is {
	case ConnectionOn:
		return "That is on already. If you do not see the tool cua_run_code, it comes with the next message of the user: say so."
	case ConnectionNever:
		return "MyWhale cannot control the computer on this Mac. Tell the user, and go on without."
	case ConnectionLeftOut:
		return "Whales may control the computer, but the user has not let you do it. You cannot change that. The user sees a card that leads to where they can. " + card
	case ConnectionBarred:
		return "Whales may control the computer, but macOS does not allow it yet. The user sees a card that leads to where they can. " + card
	}
	return "MyWhale can control the computer, but this is switched off. You cannot switch it on. The user sees a card that leads to the switch. Say so in one short sentence, and stop there: you have the tool with the next message after it is on."
}
