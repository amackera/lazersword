// lazersword: report interactive Pi sessions through lazersword-notify.
// Installed by lzr hooks in Pi's global extensions directory.
import { execFile } from "node:child_process";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

export default function (pi: ExtensionAPI) {
  if (!process.env.TMUX && !process.env.LAZERSWORD_WINDOW) return;

  // Keep writes in order without holding up Pi's tools. Drain the queue before
  // shutdown, including when /new, /resume, /fork or /reload replaces us.
  let pending = Promise.resolve();
  function report(ctx: ExtensionContext, event: string, error?: string) {
    // A script or child running pi -p can inherit the interactive pane's env.
    if (ctx.mode !== "tui") return;
    const body = JSON.stringify({
      hook_event_name: event,
      harness: "pi",
      session_id: ctx.sessionManager.getSessionId(),
      cwd: ctx.cwd,
      error,
    });
    pending = pending.then(() => new Promise<void>((resolve) => {
      const child = execFile("lazersword-notify", { timeout: 3000 }, () => resolve());
      child.stdin?.on("error", () => {}); // missing or already exited
      child.stdin?.end(body);
    })).catch(() => {}); // reporting must never fail the session
  }

  pi.on("session_start", (_, ctx) => report(ctx, "SessionStart"));
  pi.on("agent_start", (_, ctx) => report(ctx, "UserPromptSubmit"));
  pi.on("tool_execution_end", (_, ctx) => report(ctx, "PostToolUse"));
  pi.on("agent_end", ({ messages }, ctx) => {
    const last = messages.findLast(m => m.role === "assistant");
    if (last?.stopReason === "error") {
      report(ctx, "StopFailure", last.errorMessage || "Pi API error");
    } else {
      report(ctx, "Stop"); // includes Escape
    }
  });
  pi.on("session_shutdown", ({ reason }, ctx) => {
    if (reason === "quit") report(ctx, "SessionEnd");
    return pending;
  });
}
