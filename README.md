<h1 align="center"><img src="brand/mywhale-banner.png" alt="MyWhale"></h1>

<p align="center"><b>A goal driven personal agent.</b><br>
Tell a whale what's on your mind.<br>
It keeps the goal, quietly, and sees it through.</p>

<p align="center">
  <a href="./README.zh-CN.md">简体中文</a> ·
  <a href="#where-it-stands">Where it stands</a> ·
  <a href="docs/internals/philosophy.md">What a whale is</a> ·
  <a href="docs/internals/principles.md">Principles</a> ·
  <a href="docs/internals/roadmap.md">Roadmap</a>
</p>

<p align="center">
  <a href="https://x.com/liustack"><img src="https://img.shields.io/badge/follow-%40liustack-black?style=flat-square&logo=x&logoColor=white" alt="Follow @liustack on X"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue?style=flat-square" alt="MIT license"></a>
  <img src="https://img.shields.io/badge/Not%20backed%20by-Y%20Combinator-FF6600?style=flat-square&logo=ycombinator&logoColor=white" alt="Not backed by Y Combinator">
</p>

Something is on your mind: a state you want to make true, or one you want to keep. Ship 1.4. Go to Tokyo at the end of March. Get the books to balance every month. A chat box answers your question, and you are still the one carrying the thing.

MyWhale is a Mac app, and each whale in it keeps one goal. You just talk. It writes the goal down and remembers the whole story. It does what it can on its own, and comes to you only when there is something to ask.

> **Still in development, with nothing to download yet.** This page describes what it is meant to be. [Where it stands](#where-it-stands) says how far along it is.

## What you can check today

You shouldn't take an AI's word for everything, and that goes for READMEs about AI too. The rules below are already in code. Each one has tests, and each one has something it can't catch.

| What might worry you | What stops it | What it can't catch | See for yourself |
| :-- | :-- | :-- | :-- |
| It says "done" when it isn't | The app looks for itself: is the file there, and was it changed after the work began? Without proof, the work is only marked as "it says it's done" | Whether the file is any good. That part is still yours | [task_test.go](task/task_test.go) |
| It guesses something, or reads it online, and remembers it as your words | When it claims you said something, the app looks for the quote in your chat history. No quote, no credit. Right after reading a web page, it can't change the memories that came from you | A web page it repeats a few turns later. That's why the quote is meant to sit next to the memory, where you can check it | [write_test.go](memory/write_test.go), [whale_test.go](memory/whale_test.go) |
| Your Mac sleeps, wakes up, and runs the missed job three times | However many runs were missed, it catches up once and notes how many it missed. If it's too late to matter, it skips | It can't work while your Mac is asleep | [run_test.go](routine/run_test.go) |

There is no number yet for how much a whale still remembers after a long time. The plan is a test before every release: plant 20 agreements, put the whale through a few rounds of trouble, and count how many it still gets right.

## Before you use it

- **Mac only.** The first version won't run on Windows or Linux.
- **DeepSeek Harness does the work.** It is DeepSeek's own program for letting AI get things done. You install it first and sign in with your own DeepSeek account, which also pays for the model usage. No other AI is supported.
- **Your chats and memories are stored on your Mac, but the model isn't.** What you say is sent to DeepSeek to be processed. MyWhale itself uploads nothing.
- **In a folder you hand over, it changes and deletes files without asking each time.** It asks before going outside that. For your first try, give it a folder you wouldn't miss.
- **No group chats and no task boards.** You came to put something down, not to pick up a team to manage.
- **No scores and no streaks.** A goal here never becomes a progress bar or a nudge. You see things move, not a report card.

This is an experiment, and it is not affiliated with DeepSeek.

## Where it stands

The groundwork is written and tested: memory, chat history, background tasks, routines, approvals and keeping track of spending. The app builds and runs from source today, and the whole of it works: the chat, the whales, artifacts, the page viewer, the commands. What is left is the last mile to a release: signing and notarizing a build you can download, not the app itself. Letting a whale push a goal forward on its own, with a spending cap and a rule for when to stop, is planned but not designed yet.

To hear when it does, click Watch on this repository, choose Custom, and tick Releases. GitHub will tell you when there is a version. The [roadmap](docs/internals/roadmap.md) lists each stage and how far it has got.

## Read more

These documents are in Chinese.

| Document | What it covers |
| :-- | :-- |
| [What a whale is](docs/internals/philosophy.md) | Why each whale keeps one goal, and why there is no "new chat" |
| [Principles](docs/internals/principles.md) | What comes first when two goals clash, and what it will never do |
| [Decisions](docs/internals/decisions.md) | Everything settled so far, why, and what would change it |
| [Architecture](docs/internals/architecture.md) | How it is built and where the data lives |
| [Design standard](docs/internals/design.md) | What the interface has to live up to |

## License

[MIT](LICENSE)
