// lazersword: report this rude session's state to lzr, the way Claude Code's hooks do.
//
// Installed by `lzr hooks` as ~/.rude/lazersword.ts and loaded from ~/.rude/init.ts. Each
// event goes to lazersword-notify as a Claude-shaped hook payload on stdin, so a rude window
// is idle, working, or done in `lzr ls` and `lazersword status` like a Claude one:
//
//   start of an interactive session   SessionStart       idle
//   a prompt goes to the model        UserPromptSubmit   working
//   the turn ends, or is cancelled    Stop               idle
//   a tool call finished              PostToolUse        a heartbeat
//   rude exits                        SessionEnd         done
//
// rude never asks before a tool runs, so it is never waiting. Outside tmux (and without
// $LAZERSWORD_WINDOW) there is no window to report for and this does nothing.

import { basename } from "node:path";

const active = () => Boolean(process.env.TMUX || process.env.LAZERSWORD_WINDOW);

export default (rude: any) => {
  if (!active()) return;

  const payload = (event: string) => {
    let session: string | null = null;
    try { const f = rude.call("session-file"); if (f) session = basename(f, ".jsonl"); } catch {}
    return JSON.stringify({ hook_event_name: event, session_id: session, cwd: process.cwd() });
  };

  // One at a time, in order: a Stop and the next queued prompt's UserPromptSubmit land
  // a moment apart, and the event file must end on the later one.
  let chain: Promise<unknown> = Promise.resolve();
  const notify = (event: string) => {
    const body = payload(event);
    chain = chain.then(async () => {
      try {
        const p = Bun.spawn(["lazersword-notify"], { stdin: new Blob([body]), stdout: "ignore", stderr: "ignore" });
        await p.exited;
      } catch {} // no lazersword-notify here: nothing to report to
    });
  };

  rude.advise("main", "lazersword", async (next: any, argv: string[]) => {
    if (!["doc", "apropos"].includes(argv[0])) {
      notify("SessionStart");
      process.on("exit", () => {
        try {
          Bun.spawnSync(["lazersword-notify"], { stdin: Buffer.from(payload("SessionEnd")), stdout: "ignore", stderr: "ignore" });
        } catch {}
      });
    }
    return next(argv);
  });

  rude.advise("prompt", "lazersword", async (next: any, ...args: any[]) => {
    notify("UserPromptSubmit");
    try { return await next(...args); } finally { notify("Stop"); }
  });

  rude.advise("run-tool", "lazersword", async (next: any, ...args: any[]) => {
    try { return await next(...args); } finally { notify("PostToolUse"); }
  });
};
