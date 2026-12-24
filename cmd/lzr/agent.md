lzr, for coding agents

lzr runs coding agents (Claude Code, Codex, others) as tmux windows and
watches their state. If you are reading this from inside lzr, you are one of
them: other agents and a person can see your state and read your screen.

WORDS
  host        a machine lzr talks to: this one, or a box over ssh ($LZR_HOST picks one)
  workspace   a folder of repositories with a tmux session of the same name
  thread      one piece of work: a branch, with a worktree per repository under
              WORKSPACE/threads/THREAD/, and the windows working on it
  window      a tmux window; in a thread it is named THREAD/PROFILE:
              fix-login/claude, fix-login/claude-2, fix-login/codex, fix-login/shell
  AGENT       a ref to a window: its name (fix-login/claude), WORKSPACE/THREAD/PROFILE, or an id
  THREAD      a thread's name, WORKSPACE/NAME, or id

STATES (lzr ls, lzr show)
  working     a turn is running; a send queues behind it
  waiting     it asked something (a permission or a question); peek shows it
  idle        ready for a prompt
  failed      the turn died (API error), or no event for 20 minutes
  shell       a window with no agent in it
  "working · 2 sub" means its subagents still run; it is not stuck.

WHERE YOU ARE
  At session start lzr told you your window, workspace, and thread. Your
  thread's directory is your worktree: commit there, on the thread's branch.
  $LAZERSWORD_WINDOW names your window. lzr ls shows the rest.

TALKING TO ANOTHER AGENT
  1. lzr ls                     find it and its state
  2. lzr peek AGENT [LINES]     read its screen first, always
  3. lzr send AGENT TEXT...     type one line and press Enter
  4. lzr wait AGENT             block until it stops working, then print its state;
                                do this instead of polling peek
  Answer a permission prompt with a send of its choice ("1", "y").
  A send is one line: for more, write a file and send its path.
  lzr log AGENT [N]             its conversation, from the transcript
  lzr interrupt AGENT           stop its turn (Esc for Claude Code)
  lzr wait AGENT [--until STATE[,STATE...]] [--timeout DUR] [--json]
    Returns when the agent is idle, waiting, failed, done, or interrupted, or in
    a state --until names (--until waiting,failed). "working · 2 sub" is working.
    Exit 0: reached, state on stdout (--json: the agent's record). Exit 2:
    --timeout (90s, 10m) passed; the state it is in is printed. Exit 3: gone.
    "waiting" means it asked something: peek, then send the answer, then wait again.
    A send takes a moment to show as working, so after one:
      lzr wait AGENT --until working --timeout 15s; lzr wait AGENT --timeout 30m
  Never send to THREAD/editor (a person's Neovim) or a service window (a log).

WORKING WITH THREADS
  lzr thread new NAME -m "brief"   a new branch and worktrees, with an agent on the brief
                                   (-w WORKSPACE, -r REPO to pick repos, --profile codex)
  lzr launch THREAD -p PROFILE     another agent in an existing thread
  lzr thread show THREAD           its windows, branch, and state
  lzr thread diff THREAD           what it changed against main
  lzr thread files THREAD          files it touched, most recent first
  lzr thread pr THREAD             push and open a draft PR per changed repository
  lzr thread serve THREAD          its own copy of the workspace's services and databases
  lzr open FILE[:LINE]             show a file to the person in the thread's editor;
                                   point at code instead of pasting it
  Lines starting "Note on FILE:LINE" are the person writing to you from that editor.
  Do not settle or archive a thread unless asked: settle closes its windows,
  archive removes its worktrees.

MACHINE-READABLE
  lzr ls --json                    every workspace, thread, and window with state
  lzr updates --json               Claude Code and Codex versions on the selected host (-a for all enabled hosts)
  lzr mcp                          the same commands as MCP tools, if your client has it registered
  lzr wait AGENT --json            the agent's record once it stops working
  Exit status is 0 on success; errors go to stderr prefixed "lzr:".
  lzr wait alone has more: 2 for a timeout, 3 for an agent that is gone.

THE TUI (what the person sees; you do not drive it)
  lzr with no arguments is a keyboard TUI: threads as cards grouped by
  needs-you, working, and settled, each card's windows in a panel at the
  right. Inside tmux it is a desk: the selected agent's real pane sits beside
  the list, and Enter hands the person the keys to it. So your pane may be on
  screen beside lzr while you work, and the person may type into it.
  Their keys: enter (go into the pane), n (next agent that needs them),
  r (next thread in review, with its diff), t (new thread), s (shell),
  v (editor), e (files), x (settle), : (palette of every command), ? (help),
  prefix+g (back to lzr from a pane).
  A thread is "in review" when its agent stopped with a diff the person has
  not seen; that is how your finished work reaches them. Stop with a short
  summary of what changed when you are done.

DON'T
  - type into a window you have not peeked at
  - address a window by tmux index; use its name
  - print secrets (~/.config/lazersword/env, *.secret)
  - kill, rename, or forget windows you did not start, unless asked

