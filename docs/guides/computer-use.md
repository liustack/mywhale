---
summary: 'How to let an AI agent control your computer on a Mac: turn it on once, allow two things in System Settings, and what it can and cannot do'
description: 'Let an AI agent control your computer on a Mac: turn it on in MyWhale, allow two things in System Settings, and answer once for each app.'
audience: user
order: 1
read_when:
  - Wanting an AI agent to click and type in Mac apps
  - System Settings asks for Accessibility, Screen Recording or System & App Protection Override
  - A whale says macOS does not allow it, or that it could not use an app
  - Wondering what a whale can do in your apps, and how to stop it
---

# Let an AI agent control your computer on a Mac {#let-an-ai-agent-control-your-computer}

Some things only live in an app with buttons. Turn on Computer Use, and a whale can open that app, read what is there, click and type, while you do something else. This takes a few minutes, once, for all your whales. You need macOS 14 or later.

## Before you turn it on {#before-you-turn-it-on}

- **It asks you before each new app.** Say yes to an app and the whale can do anything in it: delete, send, order. It doesn't ask again at each step. So say no to your bank.
- **Some apps are always off limits.** Keychain Access, password managers, System Settings, terminal apps and MyWhale itself. No whale gets in, and you are not asked.
- **It sees your screen.** Whatever is on it can end up in what the whale reads.

## Turn it on {#turn-it-on}

1. In MyWhale, open the Window menu, choose Connectors, then Computer Use.
2. Turn on Let whales use this Mac.
3. Two rows appear, Click and Type and See the Screen. Click Allow… next to the first one. System Settings opens, with a small card beside it that says what to click on your version of macOS.
4. Do the same for See the Screen.

Each row turns to Ready by itself. You don't need to restart MyWhale.

In System Settings, the name to look for is **MyWhale Computer Use**. It is a small program that comes with MyWhale and does the clicking.

## Allow it on macOS 27.3 or later {#macos-27-3}

Click and Type is under Privacy & Security, System & App Protection Override.

1. Click the plus button. Under Recently Requested, pick MyWhale Computer Use. If it isn't there, drag it in from the card.
2. Choose Override System Protections, confirm each line, and enter your password.

macOS warns you in red that this gives control of the whole Mac. That is true. What holds a whale back after that is MyWhale, which asks you before each new app.

**If you'd rather not,** pick Choose Apps instead and tick the ones you want. Whales can then work in those apps only, without the mouse and keyboard. When a whale needs another app, the chat names it, and you can add it in the same place.

See the Screen is a switch under Screen & System Audio Recording.

## Allow it on older versions of macOS {#older-macos}

Both are a switch next to MyWhale Computer Use, under Privacy & Security.

| Row in MyWhale | Up to macOS 26 | macOS 27.0 to 27.2 |
| --- | --- | --- |
| Click and Type | Accessibility | Device Control and Data Access |
| See the Screen | Screen Recording, or Screen & System Audio Recording | Screen & System Audio Recording |

## Give a whale something to do {#give-it-something-to-do}

Say it in the chat, as you would to a person: "Open Notes and put today's list into a new note." The first time it wants an app, a question appears in the chat:

- **Yes, but ask again later** is for now.
- **Yes, and don't ask again** is for good, and for all your whales.
- **No** keeps it out. It finds another way or tells you it can't.

While it works, the top of the window says which app it is in. Click that to see the step it is on, with a picture of the app if the whale has looked at the screen.

Only one whale uses the Mac at a time. A second one waits, and its chat says who it is waiting for. It goes on by itself when the first is done.

To stop it, click the stop button in the chat. What it has already clicked can't be taken back, and the chat says which apps it was in.

## When it wants your mouse and keyboard {#your-mouse-and-keyboard}

A whale works in the background, so your pointer stays yours. Some things don't work that way. Then it asks, with the app and its reason on the question:

- **Yes** lets it use your mouse and keyboard in any app you've allowed, until you quit MyWhale at the latest.
- **No**, or no answer, and your mouse and keyboard are not touched.

While it uses them, the top of the window says "Using your mouse in Notes". Move the mouse or press a key, and it finishes the one move it is making, then waits. It goes on once you have been still for about two seconds. If you keep going, it leaves that step for now.

## Be asked about an app again {#be-asked-again}

Apps you said "Yes, and don't ask again" to are listed under Computer Use in Connectors. Click the minus button next to one to remove it. The next time a whale wants that app, you are asked again, even in a chat that is already using it.

## Leave one whale out {#leave-one-whale-out}

In Connectors, Computer Use, open More and untick that whale in the menu that says who can use it. The others are not affected. To pick the few that may, untick All whales, then tick them one by one. Turning off Let whales use this Mac stops it for all of them.

## When it doesn't work {#when-it-does-not-work}

| What you see | What to do |
| --- | --- |
| "macOS doesn't allow this yet" in the chat | Someone turned the permission off. Allow it again under Computer Use, then ask the whale to go on |
| "It couldn't use Notes" in the chat | You picked some apps only. Add this one in System Settings |
| A row stays at Allow… | Check that MyWhale Computer Use is on in System Settings, and not another program with a similar name |
| A whale says it can't see the screen | It may run on a model that can't read images, such as DeepSeek-V4-Pro. Choose DeepSeek-V4.1-Flash under Advanced on the right, or in Settings, General |
| "Not available for now" | Update MyWhale. Everything else keeps working |
