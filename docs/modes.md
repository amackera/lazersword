# Modes: the plan

Status: a proposal, 2026-12-21; nothing is built. How a post starts, who
may edit it, and how it publishes were decided the same day. It stands on the
thread's editor, which is in PR 85 with its plan, `docs/editor.md`; the
week of living with that comes first. The desk is in [desk.md](desk.md),
services in [services.md](services.md), terms in
[GLOSSARY.md](../GLOSSARY.md).

## Why

lzr treats every thread as code: an agent on the stage, a diff against
main, a pull request at the end. A blog post is also a branch and an
agent, but you do the writing, the agent reads over your
shoulder, and you want the page beside the text. A novel and a podcast
script differ again.

Emacs answers this with major modes. The buffer stays a buffer; the mode
says what it is for. lzr's buffer is the thread.

## What a mode is

**A mode is the kind of work a thread is.** It is one more fact about a
thread, and it answers six questions:

| | code, as today | blog |
| --- | --- | --- |
| What does the thread open with? | worktrees, an agent working on the prompt | worktrees, a new draft in the editor, an agent waiting |
| What does the stage show? | the agent | the editor |
| What is the agent told? | nothing extra | you are an editor; change the draft only when asked |
| What runs beside it? | nothing until `thread serve` | the site's preview |
| What is a change? | lines | words |
| What is done? | a pull request | the checks pass, then a push to main |

Code is a mode with no special case for it: a thread that says nothing
is a code thread, and behaves exactly as it does now.

Two words need care. The right side of the desk is already the **stage**,
so the parts of a mode's work are **steps**. And "mode" here is never
Neovim's modes or an agent's permission mode.

## Principles

- **You never pick a mode from a menu.** [direction.md](direction.md)
  says what you type decides what happens. A word at the start of the
  prompt names the mode; without one the thread is code.
- **A mode arranges what exists.** It chooses among the editor, the
  agent, services, the diff, and pull requests. If a mode needs
  something new, that thing is built for every thread first.
- **Text belongs to Neovim.** Spelling, wrapping, and counting words are
  the editor's. lzr says which mode it is; it does not become a writing
  app.
- **Modes are data in the end, not at the start.** The format is taken
  from two modes that work, code and blog. Designed earlier, it would be
  a guess.

## Blog mode, as it would feel

1. Press `t` in the site's workspace and type `post: owning your tools`.
2. A thread opens. The draft exists, with its front matter, and is in
   your Neovim on the stage with the keys. The preview is running and
   its address is on the thread's service row.
3. You write. Each save reloads the page.
4. Select a paragraph, `<leader>a`, "is this too smug?" The agent
   answers in its pane. Ask it to fix the paragraph and it edits the
   draft, which reloads in front of you.
5. Ship: lzr runs the checks and shows what failed. When nothing did, it
   asks once, and a `y` pushes the post to main, which publishes it.

### What each part stands on

**Starting it.** Code is the default everywhere, the site's workspace
included: "fix the header" there opens a coding agent. Only the mode's
word at the start of the prompt, `post:`, starts a post (decided
2026-12-21). Nothing is guessed from the repository. lzr looks at the
repositories only after that, to find which one is the site: for Hugo,
the one with `hugo.toml` (or `.yaml`, `.json`), or an older `config.*`
beside `content/`. A workspace with no site says so.

`lzr thread new --mode` does the same from a shell, and `lzr thread mode
THREAD MODE` changes a thread whose prefix you forgot.

**Opening.** `thread.new` treats the message as the agent's brief. In
blog mode the text after `post:` is the title: it names the thread and
the draft, and the agent starts with no message. It does have to start,
because `lzr note` needs a live agent. The draft is made with the site's
own `hugo new content`, so its archetype applies. `thread.editor`
refuses a file that is not there, so the draft is made first.

**The stage.** The desk follows a thread's agent. In blog mode it
follows the editor instead: one choice in the TUI's `target`. `v` and
Enter keep their meanings.

**The preview.** This is a service, with nothing new to invent. The
site's `lazersword.json` gives the component a `run`:

```json
"site": { "run": "hugo server --buildDrafts --port $PORT", "ready": "/" }
```

Opening the thread calls `thread.serve`, which already runs it in the
thread's worktree on its own port; settling stops it. Two posts have two
previews. The page opens in your browser, because a terminal cannot show
it. Two limits:

- The box's `main` has no recipe, so the site needs a workspace of its
  own (`lzr workspace adopt`).
- From a box the page comes through `t`, the tunnel. It takes the same
  port number here when that is free. When it is not, Hugo's live reload
  will probably look for the wrong port. To test.

**The agent's instructions.** The SessionStart hook already tells an
agent its window and thread, and says it again after a resume, a clear,
or a compaction. The mode's text goes there. Whether Codex reads that
output is to check.

**Writing.** lzr starts the editor with the mode's name in it and fires
one event, so your config can do what it likes with "this is a blog
thread". lzr's plugin turns on wrap, line breaks at words, and spelling
in prose buffers, only where your config has not set them, and
`vim.g.lzr` turns that off.

**The diff.** A changed word in a paragraph marks the whole line.
`thread diff` gets a word diff, and blog mode asks for it.

**Review.** A thread is in review when its tree moved since the last
mark. In a post most of that movement is your own typing, so your own
words would come back to you as work to review. In blog mode the mark
moves whenever you prompt the agent: review then means what changed
since you last spoke to it.

**Shipping.** A post publishes by a push to main (decided 2026-12-21).
Ship is new, since lzr only knows how to open pull requests today:

1. Run the checks in the worktree: the site builds, and `draft` is off.
2. Commit what is uncommitted, with the post's title as the message.
3. Bring in the site's main if it has moved, and run the checks again.
   A conflict stops here and is yours or the agent's to settle.
4. Show what will be pushed and ask. Only a `y` pushes the thread's
   branch to main, never with force. The agent is told not to push.

`publish = "pr"` in the mode takes the other road: steps 1 and 2, then
`thread pr`, with the post's title and summary in place of the thread's
name and the agent's last message.

## Minor modes

The four that were named belong to two owners, and neither needs a new
kind of object:

| | Owner | How |
| --- | --- | --- |
| Spell check | Neovim | on for prose, as above |
| Word count | Neovim | `wordcount()`, for your status line |
| Preview | lzr | `thread serve`, in any mode |
| Agent only suggests | lzr | the instructions |

So a minor mode is a setting that a major mode has a default for and a
thread can change. There is no registry of them.

**Agent only suggests** is where a blog thread starts, not a lock: the
agent comments until you ask for an edit, and then it edits the draft
(decided 2026-12-21). The instructions say so, and nothing refuses the
edit.

Two writers in one file can lose work, because Neovim will not reload a
buffer with unsaved changes. So in a blog thread `<leader>a` saves the
draft before it sends the note. If you type on while the agent edits,
Neovim warns before it overwrites the file; slice A should show how
often that happens.

A mode that must never edit would pass the agent's own flag for refusing
edits from the profile, as `plan_args` does. Nothing needs it yet.

## The format, later

Roughly what blog mode would become. The keys are a sketch, to be
settled by extracting them:

```toml
# ~/.config/lazersword/modes/blog.toml
word   = "post"                                  # post: ... in the t form
site   = ["hugo.toml", "hugo.yaml", "hugo.json"]  # the repository a post goes in
draft  = "content/posts/{slug}.md"
new    = "hugo new content posts/{slug}.md"
stage  = "editor"
serve  = ["site"]                                # components of lazersword.json
suggest = true
diff   = "words"
instructions = """
You are the editor of this post, not its author. ...
"""

[ship]
publish = "main"                                 # or "pr"
checks = ["hugo", "! grep -Eq '^draft *[:=] *true' {draft}"]
```

- code and blog ship inside the binary. A file of the same name replaces
  one; a new name adds a mode.
- `serve` names components and does not define them. How a site runs is
  the recipe's, and is said once.
- A mode runs commands, so it is read only from your own config, never
  from a repository. A repository can be recognised as the site; it
  cannot say what runs.
- The [atlas](atlas.md) will hold what a person declares, profiles
  included. Modes go there too when it exists, which is also how a box
  gets them. Until then each host needs its own copy.

### Would it hold the others?

| | Workspace and thread | What is different |
| --- | --- | --- |
| Novel | the book; a chapter, or one pass over all of it | no preview; months in one thread |
| Podcast script | the show; an episode | length is minutes read aloud, not words |
| Video script | the channel; a video | the same, and shots beside the words |

All of them need every key to be optional. Novel is the best test of the
format, since it uses the fewest parts blog does. If it needs Go, the
format is wrong.

Threads and agent orchestration are what code mode is already. More of
that, such as a thread that knows which thread opened it, is its own
plan.

## Steps

A mode could also name steps, such as draft, polish, and ship, each with
its own arrangement of the desk. This is the least certain part. `v`,
Enter, and the diff already reach each arrangement in one key, and a
desk that rearranges itself breaks "nothing moves". So steps are left
out until writing real posts shows a key that is pressed every time. If
they come, you move them; lzr never does.

## Slices

### A. One post by hand

No code, after the editor's week. Give the site a workspace and a `run`,
open a thread, `thread serve`, `v`, and write a real post with
`<leader>a`. Write down every command that was the same each time. That
list is blog mode, and it replaces any part of this page it disagrees
with.

### B. Blog mode, in Go

`Mode` on the thread and in the store; the `post:` prefix and `thread mode`;
the draft, the editor on the stage, the preview; the instructions
through the hook; the editor's event and prose settings.

Done when `post: a title` puts the keys in a draft with its preview
running, and any prompt without the prefix behaves as before.

### C. Finishing a post

The word diff, for every thread; the review mark that follows your
prompts; and ship, to main or as a pull request.

Done when a post goes from `t` to main without leaving lzr, except to
look at the page, and a failed check, a conflict, or anything but `y`
pushes nothing.

### D. The format

Code and blog become files, read and validated with one error naming the
key, as recipes are. Then novel mode is written as a file.

Done when novel works with no change in Go. Scripts follow the same way.

A, then B, C, D. The rules in [threads.md](threads.md) hold.
