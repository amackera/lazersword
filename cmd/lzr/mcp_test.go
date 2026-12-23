package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// mcpSession sends each request line and returns the answers, decoded.
func mcpSession(t *testing.T, run func(context.Context, []string) (string, error), lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := runMCP(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, run); err != nil {
		t.Fatal(err)
	}
	var resps []map[string]any
	dec := json.NewDecoder(&out)
	for dec.More() {
		var r map[string]any
		if err := dec.Decode(&r); err != nil {
			t.Fatal(err)
		}
		resps = append(resps, r)
	}
	return resps
}

func TestMCPHandshakeAndList(t *testing.T) {
	resps := mcpSession(t, nil,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"nope"}`,
	)
	if len(resps) != 3 {
		t.Fatalf("got %d answers, want 3 (a notification gets none): %v", len(resps), resps)
	}
	init := resps[0]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-03-26" {
		t.Errorf("protocol %v, want the client's", init["protocolVersion"])
	}
	if !strings.Contains(init["instructions"].(string), "lzr peek AGENT") {
		t.Error("instructions are not the agent guide")
	}
	var names []string
	for _, tool := range resps[1]["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	for _, want := range []string{"guide", "ls", "peek", "send", "thread_new", "thread_diff"} {
		if !slices.Contains(names, want) {
			t.Errorf("tools lack %q: %v", want, names)
		}
	}
	for _, gone := range []string{"thread_settle", "thread_archive", "kill", "thread_pr"} {
		if slices.Contains(names, gone) {
			t.Errorf("tools offer %q, which destroys or publishes", gone)
		}
	}
	if resps[2]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Errorf("unknown method: %v", resps[2])
	}
}

func TestMCPToolsRunTheCLI(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("LAZERSWORD_WORKSPACE", "stack")
	var got [][]string
	run := func(_ context.Context, args []string) (string, error) {
		got = append(got, args)
		if args[0] == "show" {
			return "", errors.New("lzr: no agent nope")
		}
		return "out of " + args[0], nil
	}
	resps := mcpSession(t, run,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"peek","arguments":{"agent":"fix/claude","lines":20}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"send","arguments":{"agent":"fix/claude","text":"go on"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"thread_new","arguments":{"name":"fix","message":"do it","repos":["app","api"]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"show","arguments":{"agent":"nope"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"send","arguments":{"agent":"fix/claude","text":"two\nlines"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"peek","arguments":{}}}`,
	)
	want := [][]string{
		{"peek", "fix/claude", "20"},
		{"send", "fix/claude", "go on"},
		{"thread", "new", "fix", "-w", "stack", "-r", "app", "-r", "api", "-m", "do it"},
		{"show", "nope"},
	}
	if len(got) != len(want) {
		t.Fatalf("ran %v, want %v", got, want)
	}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("call %d ran %v, want %v", i, got[i], want[i])
		}
	}
	result := func(i int) (string, bool) {
		r := resps[i]["result"].(map[string]any)
		return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"].(bool)
	}
	if text, isErr := result(0); text != "out of peek" || isErr {
		t.Errorf("peek: %q %v", text, isErr)
	}
	for _, i := range []int{3, 4, 5} {
		if text, isErr := result(i); !isErr {
			t.Errorf("call %d is not an error: %q", i, text)
		}
	}
}
