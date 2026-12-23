package main

// lzr mcp is lzr as an MCP server on stdin and stdout, for Claude Code,
// Codex, Cursor, or any other MCP client: each tool runs the lzr command of
// the same name in this binary and returns what it printed, so a tool says
// exactly what the CLI says. The guide (lzr --agent) is the server's
// instructions. Commands that destroy or publish (settle, archive, kill,
// pr) are left out: an agent asked for them runs the CLI, where its own
// permission prompts apply.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// mcpProtocol is the newest MCP revision this server speaks; a client asking
// for one it knows is answered with that one.
const mcpProtocol = "2025-06-18"

var mcpProtocols = []string{"2024-11-05", "2025-03-26", "2025-06-18"}

// mcpTool is one tool: its schema for tools/list and how its arguments
// become an lzr command line.
type mcpTool struct {
	Name        string
	Description string
	ReadOnly    bool
	Params      []mcpParam
	Args        func(a mcpArgs) ([]string, error)
}

type mcpParam struct {
	Name, Type, Description string
	Required                bool
}

// mcpArgs is a tools/call's arguments.
type mcpArgs map[string]any

func (a mcpArgs) str(k string) string {
	switch v := a[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func (a mcpArgs) need(k string) (string, error) {
	if s := strings.TrimSpace(a.str(k)); s != "" {
		return s, nil
	}
	return "", fmt.Errorf("%s is required", k)
}

func (a mcpArgs) flag(k string) bool { v, _ := a[k].(bool); return v }

func (a mcpArgs) list(k string) []string {
	var out []string
	switch v := a[k].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case string:
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

var (
	pAgent  = mcpParam{"agent", "string", "the agent: its window name (THREAD/PROFILE, e.g. fix-login/claude), WORKSPACE/THREAD/PROFILE, or id", true}
	pThread = mcpParam{"thread", "string", "the thread: its name, WORKSPACE/NAME, or id", true}
)

// one is a command of one required argument.
func one(cmd []string, k string) func(mcpArgs) ([]string, error) {
	return func(a mcpArgs) ([]string, error) {
		v, err := a.need(k)
		return append(append([]string{}, cmd...), v), err
	}
}

var mcpTools = []mcpTool{
	{Name: "guide", ReadOnly: true,
		Description: "How lzr works, for an agent: the words (workspace, thread, window), the states, how to talk to another agent, the thread commands, and what the person sees in the TUI. Read it first.",
		Args:        func(mcpArgs) ([]string, error) { return []string{"--agent"}, nil }},
	{Name: "ls", ReadOnly: true,
		Description: "Every workspace, thread, and window on the host, with each agent's state (working, waiting, idle, failed, shell).",
		Params:      []mcpParam{{"json", "boolean", "the full records as JSON instead of the table", false}},
		Args: func(a mcpArgs) ([]string, error) {
			if a.flag("json") {
				return []string{"ls", "--json"}, nil
			}
			return []string{"ls"}, nil
		}},
	{Name: "attention", ReadOnly: true,
		Description: "The agents and threads that need a person: waiting on a question, failed, or finished with a diff to review.",
		Args:        func(mcpArgs) ([]string, error) { return []string{"attention"}, nil }},
	{Name: "show", ReadOnly: true, Description: "One agent in detail: state, lifecycle, directory, profile, subagents, recent events.",
		Params: []mcpParam{pAgent}, Args: one([]string{"show"}, "agent")},
	{Name: "peek", ReadOnly: true,
		Description: "What an agent's screen shows now. Read it before sending to the agent: it shows a question or permission prompt waiting for an answer.",
		Params:      []mcpParam{pAgent, {"lines", "integer", "how many lines from the bottom (default 40)", false}},
		Args: func(a mcpArgs) ([]string, error) {
			ag, err := a.need("agent")
			if n := a.str("lines"); n != "" {
				return []string{"peek", ag, n}, err
			}
			return []string{"peek", ag}, err
		}},
	{Name: "log", ReadOnly: true, Description: "The last entries of an agent's conversation, from its transcript.",
		Params: []mcpParam{pAgent, {"n", "integer", "how many entries (default 40)", false}},
		Args: func(a mcpArgs) ([]string, error) {
			ag, err := a.need("agent")
			if n := a.str("n"); n != "" {
				return []string{"log", ag, n}, err
			}
			return []string{"log", ag}, err
		}},
	{Name: "send",
		Description: "Type one line into an agent and press Enter. Peek first. A working agent queues it; answer a permission prompt with the choice it shows (\"1\", \"y\"). For more than one line, write a file and send its path.",
		Params:      []mcpParam{pAgent, {"text", "string", "the line to type", true}},
		Args: func(a mcpArgs) ([]string, error) {
			ag, err := a.need("agent")
			if err != nil {
				return nil, err
			}
			text, err := a.need("text")
			if strings.ContainsAny(text, "\r\n") {
				return nil, fmt.Errorf("text is one line; write a file and send its path")
			}
			return []string{"send", ag, text}, err
		}},
	{Name: "interrupt", Description: "Stop an agent's turn (its profile's interrupt key, Esc for Claude Code).",
		Params: []mcpParam{pAgent}, Args: one([]string{"interrupt"}, "agent")},
	{Name: "thread_new",
		Description: "Open a thread: a new branch with a worktree per repository, and with a message an agent working on it.",
		Params: []mcpParam{
			{"name", "string", "the thread's name, also its branch", true},
			{"message", "string", "the agent's brief; without it the thread has only its shell", false},
			{"workspace", "string", "the workspace (default the caller's own, else main)", false},
			{"repos", "array", "repositories to include (default every one in the workspace; required on main)", false},
			{"profile", "string", "the agent's profile, e.g. claude or codex", false},
		},
		Args: func(a mcpArgs) ([]string, error) {
			name, err := a.need("name")
			args := []string{"thread", "new", name}
			if w := a.str("workspace"); w != "" {
				args = append(args, "-w", w)
			} else if w := callerWorkspace(); w != "" {
				args = append(args, "-w", w)
			}
			for _, r := range a.list("repos") {
				args = append(args, "-r", r)
			}
			if p := a.str("profile"); p != "" {
				args = append(args, "--profile", p)
			}
			if m := a.str("message"); m != "" {
				args = append(args, "-m", m)
			}
			return args, err
		}},
	{Name: "launch", Description: "Add an agent to an existing thread, in its first worktree.",
		Params: []mcpParam{pThread, {"profile", "string", "e.g. claude or codex (default the config's)", false}, {"model", "string", "the agent's --model", false}},
		Args: func(a mcpArgs) ([]string, error) {
			t, err := a.need("thread")
			args := []string{"launch", t}
			if p := a.str("profile"); p != "" {
				args = append(args, "-p", p)
			}
			if m := a.str("model"); m != "" {
				args = append(args, "-m", m)
			}
			return args, err
		}},
	{Name: "thread_show", ReadOnly: true, Description: "One thread in detail: its branch, worktrees, windows, and state.",
		Params: []mcpParam{pThread}, Args: one([]string{"thread", "show"}, "thread")},
	{Name: "thread_diff", ReadOnly: true, Description: "What a thread changed against main, per repository.",
		Params: []mcpParam{pThread, {"full", "boolean", "the whole diff, not only the stat", false}},
		Args: func(a mcpArgs) ([]string, error) {
			t, err := a.need("thread")
			if a.flag("full") {
				return []string{"thread", "diff", t, "--full"}, err
			}
			return []string{"thread", "diff", t}, err
		}},
	{Name: "thread_files", ReadOnly: true, Description: "The files a thread touched, the ones its agents changed last first.",
		Params: []mcpParam{pThread}, Args: one([]string{"thread", "files"}, "thread")},
	{Name: "open",
		Description: "Show a file to the person in the thread's editor, at a line. Use it to point at code instead of pasting it.",
		Params:      []mcpParam{{"file", "string", "FILE or FILE:LINE; from inside a thread its name is enough", true}, {"thread", "string", "the thread (default this window's)", false}},
		Args: func(a mcpArgs) ([]string, error) {
			f, err := a.need("file")
			if t := a.str("thread"); t != "" {
				return []string{"open", "-t", t, f}, err
			}
			return []string{"open", f}, err
		}},
}

// mcpTimeout bounds one tool's command.
const mcpTimeout = 2 * time.Minute

// runMCP serves MCP on in and out until in ends: newline-delimited JSON-RPC.
func runMCP(in io.Reader, out io.Writer, run func(ctx context.Context, args []string) (string, error)) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(rpcError(nil, -32700, "parse error"))
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue // a notification: initialized, cancelled; nothing answers one
		}
		resp := mcpHandle(req.ID, req.Method, req.Params, run)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

func rpcError(id json.RawMessage, code int, msg string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}}
}

func rpcResult(id json.RawMessage, result any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

func mcpHandle(id json.RawMessage, method string, params json.RawMessage, run func(context.Context, []string) (string, error)) map[string]any {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &p)
		version := mcpProtocol
		for _, v := range mcpProtocols {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		return rpcResult(id, map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "lzr", "version": "1"},
			"instructions":    agentGuide,
		})
	case "ping":
		return rpcResult(id, map[string]any{})
	case "tools/list":
		tools := make([]map[string]any, 0, len(mcpTools))
		for _, t := range mcpTools {
			tools = append(tools, t.schema())
		}
		return rpcResult(id, map[string]any{"tools": tools})
	case "tools/call":
		var p struct {
			Name      string  `json:"name"`
			Arguments mcpArgs `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return rpcError(id, -32602, "invalid params")
		}
		for _, t := range mcpTools {
			if t.Name != p.Name {
				continue
			}
			args, err := t.Args(p.Arguments)
			if err != nil {
				return rpcResult(id, toolText(err.Error(), true))
			}
			ctx, cancel := context.WithTimeout(context.Background(), mcpTimeout)
			defer cancel()
			text, err := run(ctx, args)
			if err != nil {
				return rpcResult(id, toolText(strings.TrimSpace(text+"\n"+err.Error()), true))
			}
			if strings.TrimSpace(text) == "" {
				text = "done"
			}
			return rpcResult(id, toolText(text, false))
		}
		return rpcError(id, -32602, "unknown tool "+strconv.Quote(p.Name))
	}
	return rpcError(id, -32601, "method not found: "+method)
}

func toolText(text string, isError bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isError}
}

func (t mcpTool) schema() map[string]any {
	props := map[string]any{}
	required := []string{}
	for _, p := range t.Params {
		prop := map[string]any{"type": p.Type, "description": p.Description}
		if p.Type == "array" {
			prop["items"] = map[string]any{"type": "string"}
		}
		props[p.Name] = prop
		if p.Required {
			required = append(required, p.Name)
		}
	}
	return map[string]any{
		"name":        t.Name,
		"description": t.Description,
		"inputSchema": map[string]any{"type": "object", "properties": props, "required": required},
		"annotations": map[string]any{"readOnlyHint": t.ReadOnly, "destructiveHint": false, "openWorldHint": false},
	}
}

// lzrCommand runs this binary with args and returns what it printed, stdout
// then stderr; an error is a nonzero exit with the reason lzr gave.
func lzrCommand(ctx context.Context, args []string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, self, args...)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr, cmd.Stdin = &o, &e, nil
	err = cmd.Run()
	text := o.String()
	if s := strings.TrimSpace(e.String()); s != "" {
		if err != nil {
			return text, fmt.Errorf("%s", s)
		}
		text += "\n" + s
	}
	return text, err
}

// callerWorkspace is the workspace the MCP client runs in: a managed one's
// $LAZERSWORD_WORKSPACE, else the tmux session of its pane, which on a host
// is the workspace of the same name. Empty outside tmux.
func callerWorkspace() string {
	if w := os.Getenv("LAZERSWORD_WORKSPACE"); w != "" {
		return w
	}
	pane := os.Getenv("TMUX_PANE")
	if pane == "" || os.Getenv("TMUX") == "" {
		return ""
	}
	out, err := exec.Command("tmux", "display-message", "-p", "-t", pane, "#S").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
