package tools_test

import (
	"testing"

	"github.com/liustack/mywhale/tools"
)

func TestConnectorOffer(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	for is, want := range map[tools.Connection]string{
		tools.ConnectionOff:     "MyWhale can use the calendar, but this is switched off. You cannot switch it on. The user sees a card that leads to the switch. Say so in one short sentence, and stop there: you have the tools with the next message after it is on.",
		tools.ConnectionLeftOut: "The calendar is on, but the user has not let you use it. You cannot change that. The user sees a card that leads to where they can. Say so in one short sentence, and stop there.",
		tools.ConnectionBarred:  "The switch for the calendar is on, but macOS does not allow it yet. The user sees a card that leads to where they can. Say so in one short sentence, and stop there.",
		tools.ConnectionOn:      "That is on already. If you do not see tools whose names begin with mcp__mac-calendar__, they come with the next message of the user: say so.",
		tools.ConnectionNever:   "MyWhale cannot use the calendar on this Mac. Tell the user, and go on without.",
	} {
		e.fake.connection = is
		e.ok(s, "connector_offer", args{"which": "calendar"}, "OfferConnection", tools.Caller{WhaleID: 1}, "calendar", want)
	}
	for is, want := range map[tools.Connection]string{
		tools.ConnectionOff:     "MyWhale can control the computer, but this is switched off. You cannot switch it on. The user sees a card that leads to the switch. Say so in one short sentence, and stop there: you have the tool with the next message after it is on.",
		tools.ConnectionLeftOut: "Whales may control the computer, but the user has not let you do it. You cannot change that. The user sees a card that leads to where they can. Say so in one short sentence, and stop there.",
		tools.ConnectionBarred:  "Whales may control the computer, but macOS does not allow it yet. The user sees a card that leads to where they can. Say so in one short sentence, and stop there.",
		tools.ConnectionOn:      "That is on already. If you do not see the tool cua_run_code, it comes with the next message of the user: say so.",
		tools.ConnectionNever:   "MyWhale cannot control the computer on this Mac. Tell the user, and go on without.",
	} {
		e.fake.connection = is
		e.ok(s, "connector_offer", args{"which": "computer"}, "OfferConnection", tools.Caller{WhaleID: 1}, "computer", want)
	}
	for is, want := range map[tools.Connection]string{
		tools.ConnectionOff:      "MyWhale has a browser for whales, but it is switched off. You cannot switch it on. The user sees a card that leads to the switch. Say so in one short sentence, and stop there: do not control the computer instead. You have the tools with the next message after it is on.",
		tools.ConnectionLeftOut:  "The browser is on, but the user has not let you use it. You cannot change that. The user sees a card that leads to where they can. Say so in one short sentence, and stop there: do not control the computer instead.",
		tools.ConnectionNoChrome: "The browser is on, but neither Google Chrome nor Microsoft Edge is installed on this Mac, and it takes one of them. The user sees a card that leads to where they can get one. Say so in one short sentence, and stop there: do not control the computer instead.",
		tools.ConnectionDown:     "The browser is on, but it does not start. The user sees a card that leads to the reason. Say so in one short sentence, and stop there: do not control the computer instead.",
		tools.ConnectionOn:       "That is on already: load the tools you need with mcp__browser__load_tools. If you do not have that, it comes with the next message of the user: say so.",
	} {
		e.fake.connection = is
		e.ok(s, "connector_offer", args{"which": "browser"}, "OfferConnection", tools.Caller{WhaleID: 1}, "browser", want)
	}
	e.rejects(s, bad{"connector_offer", args{"which": "camera"}, "must be one of browser, calendar, reminders, computer"})
}
