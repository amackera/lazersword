package main

// lzr open and lzr note: the two verbs between a thread's editor and its
// agent (docs/editor.md). open shows a file in the thread's editor, which is
// how an agent, or a person at a shell, points at something. note sends a
// sentence about a place in a file to the thread's agent, which is what the
// editor's plugin runs. Both name a place as FILE[:LINE], and neither needs
// to be told the thread when the file is inside one.

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/amackera/lazersword/internal/client"
	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/proto"
)

// placeRe is FILE:LINE, FILE:LINE-END, or FILE:LINE:COLUMN as a compiler
// prints it; the column is dropped.
var placeRe = regexp.MustCompile(`^(.+?):(\d+)(?:-(\d+)|:\d+)?:?$`)

// parsePlace splits FILE[:LINE[-END]]. A name with no line number is the
// file alone.
func parsePlace(arg string) (file string, line, end int) {
	m := placeRe.FindStringSubmatch(arg)
	if m == nil {
		return arg, 0, 0
	}
	line, _ = strconv.Atoi(m[2])
	end, _ = strconv.Atoi(m[3])
	if line <= 0 {
		return arg, 0, 0
	}
	if end < line {
		end = 0
	}
	return m[1], line, end
}

// editorThread is the thread an editor verb is about when -t names none:
// the one the window it runs in belongs to, else "" for the supervisor to
// find from the file.
func editorThread(flag string) string {
	if flag != "" {
		return flag
	}
	return os.Getenv("LAZERSWORD_THREAD")
}

// herePath is a file as the supervisor should be told it. One that exists
// under the current directory is made absolute, so the supervisor can find
// its thread from it; so is any other when no thread is known, since the
// current directory is then all there is to go on. With a thread, a name
// that is not here is left for the supervisor to look up in the thread. On
// a box the current directory is not the box's, and the name goes as it is.
func herePath(cfg config.Config, file, thread string) string {
	if file == "" || filepath.IsAbs(file) || box(cfg) != nil {
		return file
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return file
	}
	if _, err := os.Stat(abs); err != nil && thread != "" {
		return file
	}
	return abs
}

const openUsage = "usage: lzr open [-t THREAD] [FILE[:LINE]]"

func cmdOpen(ctx context.Context, cfg config.Config, c *client.Client, args []string) error {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	thread := fs.String("t", "", "thread (default: this window's, else the one whose folder holds FILE)")
	if err := fs.Parse(flagsFirst(args)); err != nil {
		return err
	}
	rest := fs.Args()
	p := proto.ThreadEditorParams{ThreadRef: proto.ThreadRef{Thread: editorThread(*thread)}}
	switch len(rest) {
	case 0:
		if p.Thread == "" {
			return fmt.Errorf("%s", openUsage)
		}
	case 1:
		file, line, _ := parsePlace(rest[0])
		p.File, p.Line = herePath(cfg, file, p.Thread), line
	default:
		return fmt.Errorf("%s", openUsage)
	}
	var a proto.AgentView
	if err := c.Call(ctx, "thread.editor", p, &a); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s/%s (%s)\n", a.Workspace, a.Name, a.Target)
	return nil
}

const noteUsage = "usage: lzr note [-t THREAD] [--quote LINE] FILE[:LINE[-END]] TEXT..."

// noteParams parses lzr note. Flags come first, so the text may hold
// words that start with a dash.
func noteParams(cfg config.Config, args []string) (proto.ThreadNoteParams, error) {
	fs := flag.NewFlagSet("note", flag.ContinueOnError)
	thread := fs.String("t", "", "thread (default: this window's, else the one whose folder holds FILE)")
	quote := fs.String("quote", "", "the first of the lines as you saw it, so the agent finds the place after the file moved")
	if err := fs.Parse(args); err != nil {
		return proto.ThreadNoteParams{}, err
	}
	rest := fs.Args()
	if len(rest) < 2 {
		return proto.ThreadNoteParams{}, fmt.Errorf("%s", noteUsage)
	}
	file, line, end := parsePlace(rest[0])
	ref := editorThread(*thread)
	return proto.ThreadNoteParams{ThreadRef: proto.ThreadRef{Thread: ref},
		File: herePath(cfg, file, ref), Line: line, End: end, Quote: *quote, Text: strings.Join(rest[1:], " ")}, nil
}

func cmdNote(ctx context.Context, cfg config.Config, c *client.Client, args []string) error {
	p, err := noteParams(cfg, args)
	if err != nil {
		return err
	}
	var res proto.ThreadNoteResult
	if err := c.Call(ctx, "thread.note", p, &res); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "sent to %s\n", res.Agent)
	return nil
}
