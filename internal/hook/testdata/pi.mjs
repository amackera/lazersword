import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import install from "../lazersword-pi.ts";

const file = process.env.LAZERSWORD_STATE + "/events/demo%2Fpi";
const read = (ext = ".json") => JSON.parse(readFileSync(file + ext, "utf8"));
const ctx = { mode: "tui", cwd: "/demo", sessionManager: { getSessionId: () => "first" } };
const handlers = {};
const pi = { on: (name, fn) => { handlers[name] = fn; } };
install(pi);
assert.ok(!handlers.project_trust);
for (const mode of ["print", "json", "rpc"]) {
  const child = { ...ctx, mode };
  handlers.session_start({}, child);
  await handlers.session_shutdown({ reason: "quit" }, child);
}
assert.ok(!existsSync(file + ".json"));

// Replacing the runtime drains pending writes without marking the pane done.
const drain = () => handlers.session_shutdown({ reason: "reload" }, ctx);
handlers.session_start({}, ctx);
await drain();
assert.equal(read().state, "idle");
assert.equal(read().session_id, "first");
assert.equal(read().harness, "pi");
assert.equal(read().cwd, "/demo");
handlers.agent_start({}, ctx);
handlers.tool_execution_end({}, ctx);
await drain();
assert.equal(read().state, "working");
assert.equal(read(".beat").event, "PostToolUse");

const finish = stopReason => handlers.agent_end({
  messages: [{ role: "assistant", stopReason, errorMessage: "fixture failure" }],
}, ctx);
finish("error");
await drain();
assert.equal(read().state, "failed");
assert.equal(read().message, "fixture failure");
handlers.agent_start({}, ctx);
finish("aborted");
await drain();
assert.equal(read().state, "idle");

ctx.sessionManager.getSessionId = () => "second";
handlers.session_start({ reason: "new" }, ctx);
handlers.agent_start({}, ctx);
finish("stop");
await drain();
assert.equal(read().event, "Stop");
assert.equal(read().session_id, "second");
await handlers.session_shutdown({ reason: "quit" }, ctx);
assert.equal(read().state, "done");

delete process.env.LAZERSWORD_WINDOW;
install({ on: () => assert.fail("registered outside tmux and lzr") });
