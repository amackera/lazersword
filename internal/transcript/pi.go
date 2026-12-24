package transcript

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/proto"
)

// LocatePi finds <timestamp>_<id>.jsonl without interpreting the id or
// project name as a glob. Two projects can encode to the same directory,
// and --session-id can give them the same id, so check the header too.
func LocatePi(home, cwd, session string) string {
	if home == "" || cwd == "" || session == "" {
		return ""
	}
	dir := config.PiSessionDir(home, cwd)
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		_, name, ok := strings.Cut(file.Name(), "_")
		if !ok || name != session+".jsonl" || !file.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, file.Name())
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		var header struct{ Type, ID, Cwd string }
		sc := bufio.NewScanner(f)
		match := sc.Scan() && json.Unmarshal(sc.Bytes(), &header) == nil &&
			header.Type == "session" && header.ID == session && header.Cwd == cwd
		f.Close()
		if match {
			return path
		}
	}
	return ""
}

// piEntries reads Pi's session v3 message entries in file order. A tool
// result is its own message, while calls share a reply with text blocks.
func piEntries(l line) []proto.Entry {
	var m struct {
		Role, ToolCallID, Model string
		Content                 json.RawMessage
		Usage                   struct{ Input, CacheRead, CacheWrite int }
	}
	if json.Unmarshal(l.Message, &m) != nil || l.ID == "" {
		return nil
	}
	at, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
	var out []proto.Entry
	add := func(e proto.Entry) {
		e.At, e.ID = at, l.ID
		if len(out) > 0 {
			e.ID += "#" + strconv.Itoa(len(out))
		}
		if m.Role == RoleAssistant {
			e.Model, e.Context = m.Model, m.Usage.Input+m.Usage.CacheRead+m.Usage.CacheWrite
		}
		out = append(out, e)
	}
	switch m.Role {
	case "toolResult":
		add(resultEntry(m.ToolCallID, m.Content))
	case RoleUser, RoleAssistant:
		var text string
		if json.Unmarshal(m.Content, &text) == nil {
			if text = strings.TrimSpace(text); text != "" {
				add(proto.Entry{Role: m.Role, Text: text})
			}
			return out
		}
		var blocks []struct {
			Type, Text, ID, Name string
			Arguments            json.RawMessage
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			return nil
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if text := strings.TrimSpace(b.Text); text != "" {
					add(proto.Entry{Role: m.Role, Text: text})
				}
			case "toolCall":
				if m.Role == RoleAssistant {
					add(toolEntry(b.Name, b.ID, b.Arguments))
				}
			}
		}
	}
	return out
}
