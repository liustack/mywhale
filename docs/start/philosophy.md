---
summary: 'Why MyWhale is this way: one whale for each goal, fewer switches, done means proof or your yes, quiet unless it needs you, memory you can read'
description: 'Learn the few ideas behind MyWhale, so you know what to hand to which whale, what to expect back, and why there is no new chat or group chat.'
audience: user
order: 2
read_when:
  - Starting with MyWhale and wondering why it works the way it does
  - Deciding whether something is a new goal, a thread or just a question
  - Looking for new chat, group chat, roles or progress bars, and wondering why MyWhale has none
  - Writing about MyWhale, naming a feature or adding a new idea to it
---

# Philosophy {#philosophy}

MyWhale is a goal-driven personal agent for your Mac. Something is on your mind: ship 1.4 this Friday, go to Tokyo at the end of March, get the books to balance every month, make sure your dad doesn't miss his checkup. You hand it to a whale, and you stop carrying it. The whale remembers the whole story, does the work when it's due, shows proof when it's done, and tells you when it's stuck.

Each idea below says what MyWhale does, why, and what you get. The last section lists what MyWhale leaves out on purpose.

When two ideas pull against each other, MyWhale decides in this order: never get something wrong without saying so, never forget, never touch what isn't yours, then how it feels, then simplicity, then size. A later one never wins over an earlier one.

## One whale for each goal {#one-whale-for-each-goal}

Each goal gets its own whale: one for shipping 1.4, one for the Tokyo trip, one for the monthly books. A whale has one chat that never ends, its own memory, and one goal. It knows only its own thing: the whale doing your books knows nothing about Tokyo. The first whale, Little Whale, looks after you: your everyday things, and whatever has no place yet. When you're not sure where something goes, tell it.

A whale's chat is the main line: you and the whale set the direction there and check the results. For a piece of work, the whale starts a thread, a side line with one job. You can open a thread, talk to it, and have it go on later. You keep your mind on goals, and the whale does its work in threads.

**Why.** One model can already write, count, translate and code, so there is no point splitting whales by skill. What a model runs short of is context: mix ten unrelated things into one chat and it starts to confuse and drop them. A goal draws a clean line around one context. Writing the release notes, fixing the code and answering feedback for 1.4 all belong to the same whale, because they share the same story.

You get:

- No retelling. Go back to the whale, and it remembers where things stand.
- Picking a whale in the sidebar is picking what it knows. There are no projects or workspaces to set up.
- One whale is enough if you want it. Tell Little Whale everything and it works like a single assistant. Most people end up wanting several, because keeping contexts and memories apart matters, unless all you ask about is the weather and what's for dinner.

## Fewer switches {#fewer-switches}

Your attention is limited, and so is a whale's. Jumping between things wears you out most: every switch means remembering where this one stands and where you left off. A whale is the same. Mix unrelated things into one context, and it answers worse and spends more.

So MyWhale gathers things by goal, not by role. Everything about one goal, its story, files, memory and threads, sits with one whale. Whales side by side work like an index for you: open one, and you're back in that goal, with no need to agree first on what you're talking about.

You don't manage sessions or tasks either. Most agents open one session per task, and tying them into one goal is left to your memory or to yet another tool. In MyWhale, a task becomes a thread under a goal. A thread never comes to you on its own: it asks its whale first, and only what the whale can't answer, an approval, or a word on whether to go on after it was cut off becomes a card in the goal's chat and an item in Need You in the sidebar. The card brings its background along, so you decide right there. You can step into a thread to look or talk to it any time, but that's your choice, never a must. Attention goes from something you have to spend to something you spend when you want to.

```mermaid
flowchart LR
  subgraph G["One goal, one whale"]
    C["Chat (main line)"] --> T["Threads"]
    C --> A["Automations"]
  end
  O["Another whale"] -- "forwards your words" --> C
  T -. "needs an approval, an answer, a go-ahead" .-> K["A card in the chat, with its background"]
  A -. "failed, paused" .-> K
  K --> N["Need You in the sidebar"]
  N --> Y(("You: decide right there"))
  Y -. "only if you want to look" .-> P["The thread's page"]
```

**Why not one assistant that does everything.** With one assistant, every time you speak you both have to line up first: which thing is this about? The more you have going on, the more often you line up, until you both wear out. Splitting by role doesn't help either: hand one goal to a writer, a translator and a manager, and you end up passing messages and making calls between them.

You get:

- Switching goals is one click in the sidebar.
- Not sure where something belongs? Tell Little Whale. It passes it to the right whale, so you don't have to sort it.
- Mention another goal's business, and the whale forwards your words to that whale. Its answer comes back where you said it, on a card you can reply on. You don't switch over and say it again, and you can see at a glance which goal it ties to.
- What needs you doesn't make you go looking. In Need You, each item says which goal it's from, what you need to decide and what happens next, so you decide it right there and move to the next. Open a thread's page when you want to look inside, not because you have to.
- Under Little Whale's chat, each goal that has something for you gets one small card: what waits for you, what has a result, where it's stuck. Nothing about how it's going. Open a card to decide right there, or write on it to that goal's whale. Little Whale only knows which cards there are, so "change this one" reaches the right whale.
- One-off work goes to a thread, not a new goal. Goals that are done get archived. The sidebar keeps only what's still on your mind.

## You say it, the whale writes the goal down {#you-say-it}

Click New Goal and tell Little Whale, in one sentence, what's on your mind. That's all. A card comes up with a codename and the goal written down. Change either if you like, click Create, and the goal's own whale gets to work. You can also just tell Little Whale "I want to go to Tokyo in March" and get the same card. When the goal takes a shape that can be checked, it writes how it will count as done, or as kept. You can change any of it, and change it back to what the whale wrote.

**Why.** "Goal" sounds like a performance review: set it, measure it, feel bad when you miss it. Most people don't want to manage goals. They want someone to keep the thing in mind.

You get:

- Nothing to fill in. No codename to pick, no form, no required questions.
- No progress bars, completion rates or streaks. A goal is never a test you can fail.

## Done means proof, or your yes {#done-means-proof}

There are three kinds of goals:

| Goal | Example | When it counts |
| --- | --- | --- |
| Has an end, and proof can be checked | Ship 1.4 | Done when there's proof: a tag, an installer, a command that ran |
| Has an end, and you decide | Settle the Tokyo plan | Done when you say so |
| Has no end | Books balance every month | Never done, only kept or not |

When a whale says something is done, it has to show proof that MyWhale checked, or you have to agree. A thread that says it finished shows what it made. A memory points back to the sentence it came from.

**Why.** An agent that grades its own work is easy to build and hard to trust. One "done" that wasn't true, and you're back to checking everything yourself.

You get:

- A "done" you can believe without opening every file.
- A goal that's done gets archived. Its chat, memories and files stay, and one message brings it back.

## It works while you're away, and stays quiet {#quiet}

A whale moves without you. Automations run when they're due or when a new file lands in a folder. Threads run on their own and report back. When a thread finishes, the whale reads the result and takes the next step itself. If there is nothing worth telling you, it stays quiet and leaves a grey line on the thread saying why. It can also set itself a time to look at something again, at most two weeks ahead, and you see it under automations. If you are typing to it, it waits for you to finish. It only comes to you for two reasons: it needs your decision, or something you asked for has a result. It says it once. Everything that needs you waits in one place, Need You.

**Why.** If it pings you to show it's busy, you're managing it again.

You get:

- A normal day where nothing shouts.
- One list to go through when you have a minute, instead of a stream of alerts.
- Work that keeps moving between your messages, without you checking in to push it.

## It asks before it touches what's yours {#asks-first}

Changing your files, spending your money and speaking for you all need your yes first. A command that can't be undone is marked in red before you approve it. Spending stops at the cap you set. Moving a goal forward never counts as permission.

**Why.** Trust breaks the first time an agent does something you didn't agree to.

You get:

- You can leave it running and walk away.
- Each approval shows what will happen, including what can't be taken back.

## Each whale sings its own song {#its-own-song}

Each whale keeps to its own chat, memory and goal. When it needs something another whale knows, it asks that whale directly, and that whale answers. Each chat keeps one line about it, which you can see and click through. Whales don't chat with each other freely, and there's no group chat.

**Why.** Copying how people organize, with meetings, managers and roles, is slow for models. In a group chat you would be the one deciding who to invite, who talks first and who has the last word.

You get:

- Results, not a meeting to watch.
- Adding a whale never adds coordination work for you.

## Memory you can read {#memory-you-can-read}

MyWhale never uses vector search or RAG, and downloads no model. Memory and the search over old chats run on files and SQLite full-text search, plus exact lookup in the original words. You can read every memory, change it or delete it, and each one points back to where it came from. To change how a whale works, tell it: "use Chinese for the weekly report" is enough.

**Why.** What a whale remembers should always trace back to real words. Exact search is also small and fast.

You get:

- No settings pages for how a whale behaves.
- When a whale recalls something, you can see where it got it.

## Your chats stay on your Mac {#on-your-mac}

Chats, memories and files are stored on your Mac. MyWhale itself uploads nothing. DeepSeek Harness, which does the work underneath, has its chat upload and telemetry turned off. Keys for the tools you connect go into the Keychain. The model isn't on your Mac: what you say is sent to DeepSeek to be answered, with your own account.

You get:

- Your history is yours, and nothing leaves your Mac except what the model needs to answer.

## Where a new thing goes {#where-a-new-thing-goes}

| The thing | Where | Example |
| --- | --- | --- |
| Can be answered on the spot | Right in the chat | Ask a question, look up a number, draft a few lines |
| You hand it off and wait for the result | A thread | Turn 30 invoices into one table |
| You'll come back and keep talking about it | A new goal | The Tokyo trip |
| Do it at a time, or when a folder gets a new file | An automation | Write the daily report at 17:00 every workday |

Any change to files in your folders gets a thread, however small, so you can see what changed.

The line between a thread and a new goal is one question: will you come back and keep talking about it? Size and time don't matter. A three-hour job where you only want the result is still a thread.

## The words MyWhale uses {#the-words}

| Word | What it is |
| --- | --- |
| Whale | Keeps one goal. Has no name of its own and goes by its goal's codename, with a face and its own memory. The first one, Little Whale, looks after you and keeps a name of its own |
| Codename | What a goal is called, on its line in the sidebar: short, fixed and one of a kind, so you and the whales can say it and pass it on. The whale picks one, you can change it |
| Chat | One per whale, never ends. What you said, what it did, what it made, what it asked you |
| Goal | One sentence: what this whale makes true, or keeps true. The whale writes it, you can change it |
| Thread | Where a whale does one job, apart from the chat. It leaves a card in the chat, tells you when it's done, and can go on later |
| Need You | Everything any whale needs your decision on: approve a step, answer a question |
| Automation | Something a whale does on its own at a time, or when a folder gets a new file |
| Artifacts | Files a whale made or changed |
| Memory | What this whale learned from you: facts, agreements, how a job is to be done. You can read, change or delete it, and see where each one came from |
| About Me | What you've told all whales about yourself |
| Skill | Something this Mac knows how to do because you installed it. Other agents can use it too. Every whale has it, and opens it only when it fits the job |
| Connector | An outside tool connected to whales. Every whale has it by default. To leave a whale out, open More in the Connectors window. The browser is on from the start. Computer use, Calendar and Reminders are turned on once, in that window |
| Archive | Put a whale away when its goal is done or no longer needed. One message brings it back |

## What MyWhale leaves out {#what-mywhale-leaves-out}

Each of these was weighed and left out. The table says why, and what to do instead.

| You might be looking for | Why it isn't here | Do this instead |
| --- | --- | --- |
| New chat | You came to hand off a thing, not to open a conversation. When a chat grows too long for the model, MyWhale carries what matters into a fresh context by itself | Go back to the whale it belongs to. For a new thing, New Goal |
| Group chat | You'd be the one deciding who's in, who talks first, who has the last word | A whale asks another whale directly |
| Reply threads | They're for many people talking over each other. Here it's you and one whale | Say it in the same chat, or start a new goal if it's a different thing |
| Roles like writer, translator or manager | The same model does all of them. Splitting by role cuts one story in two | Install a skill someone else has worked out. Any whale can use it |
| Progress bars, scores, streaks | They turn a goal into a test | The whale tells you when it's done, stuck or slipped |
| Settings pages for how a whale behaves | Settings pile up and nobody reads them | Tell the whale. It remembers, and you can see and delete the memory |
| Vector search, RAG, a downloaded model | You couldn't see why it remembered something | Full-text search over the real words |
| A code editor, file tree or diff review | MyWhale isn't a development environment | Open files in place and tell the whale what's wrong |
| Agents other than DeepSeek Harness | Doing one well beats doing several halfway | Install DeepSeek Harness, the app or the command line |
