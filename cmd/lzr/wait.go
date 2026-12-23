package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amackera/lazersword/internal/client"
	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// What lzr wait exits with when it did not see the state it waited for.
const (
	exitTimeout = 2 // --timeout passed first
	exitGone    = 3 // no such agent, or its window or process is gone
)

// exitError is an error that picks the exit status; main prints it like any other.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// waitStates are the states --until takes. The default is every one an
// agent stops in: anything but working, and but unknown, which is an agent
// that has not reported yet.
var (
	waitStates  = []model.Activity{model.ActivityWorking, model.ActivityWaiting, model.ActivityIdle, model.ActivityDone, model.ActivityFailed, model.ActivityInterrupted, model.ActivityUnknown}
	waitDefault = []model.Activity{model.ActivityIdle, model.ActivityWaiting, model.ActivityFailed, model.ActivityDone, model.ActivityInterrupted}
)

// waitRecheck is how often wait asks for the agent again while it listens
// to events: a state that changes with the clock alone (working to failed
// after stuck_after) may publish none. waitPoll is the pace without events.
var (
	waitRecheck = 5 * time.Second
	waitPoll    = time.Second
)

func parseUntil(s string) ([]model.Activity, error) {
	if s == "" {
		return waitDefault, nil
	}
	var states []model.Activity
	for _, f := range strings.Split(s, ",") {
		st := model.Activity(strings.TrimSpace(f))
		if !slices.Contains(waitStates, st) {
			names := make([]string, len(waitStates))
			for i, w := range waitStates {
				names[i] = string(w)
			}
			return nil, fmt.Errorf("--until %q is not a state; one or more of %s", f, strings.Join(names, ", "))
		}
		states = append(states, st)
	}
	return states, nil
}

// cmdWait blocks until the agent is in one of the --until states, and
// prints the state. It listens to the supervisor's events, so it returns
// when the agent's hook reports, and asks again every waitRecheck in case
// an event was missed. "working · 2 sub" is working: the activity decides.
func cmdWait(ctx context.Context, c *client.Client, args []string) error {
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	untilFlag := fs.String("until", "", "states to wait for, comma-separated (default idle,waiting,failed,done,interrupted)")
	timeout := fs.Duration("timeout", 0, "give up after this long, e.g. 90s or 10m (default: never)")
	asJSON := fs.Bool("json", false, "print the agent record")
	if err := fs.Parse(flagsFirst(args, "json")); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: lzr wait AGENT [--until STATE[,STATE...]] [--timeout DUR] [--json]")
	}
	until, err := parseUntil(*untilFlag)
	if err != nil {
		return err
	}
	if *timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *timeout)
		defer cancel()
	}
	ref := proto.AgentRef{Agent: fs.Arg(0)}
	every := waitRecheck
	if _, err := c.Subscribe(ctx, 0); err != nil {
		every = waitPoll // no event stream: poll
	}
	var a proto.AgentView
	print := func(state string) {
		if *asJSON {
			_ = json.NewEncoder(stdout).Encode(a)
			return
		}
		fmt.Fprintln(stdout, state)
	}
	timedOut := func() error {
		if a.ID != "" {
			print(string(a.Activity))
		}
		return &exitError{exitTimeout, fmt.Sprintf("%s did not reach %s within %s", ref.Agent, joinStates(until), *timeout)}
	}
	get := func() error {
		var got proto.AgentView
		err := c.Call(ctx, "agent.get", ref, &got)
		var perr *proto.Error
		switch {
		case err == nil:
			a = got
			return nil
		case errors.Is(err, context.DeadlineExceeded):
			return timedOut()
		case errors.As(err, &perr) && perr.Code == proto.ErrNotFound:
			if a.ID != "" {
				print("gone")
			}
			return &exitError{exitGone, perr.Message}
		}
		return err
	}
	if err := get(); err != nil {
		return err
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		switch {
		case a.Lifecycle != model.LifecycleGone && slices.Contains(until, a.Activity):
			print(string(a.Activity))
			return nil
		case a.Lifecycle == model.LifecycleGone:
			print("gone")
			return &exitError{exitGone, ref.Agent + " is gone: its window closed"}
		case a.Lifecycle == model.LifecycleExited || a.Lifecycle == model.LifecycleShell:
			// Its process ended without one of the states; none will come.
			print("gone")
			return &exitError{exitGone, ref.Agent + " is gone: no agent runs in its window"}
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return timedOut()
			}
			return ctx.Err()
		case <-c.Done():
			return fmt.Errorf("the supervisor went away: %v", c.Err())
		case ev := <-c.Events:
			switch {
			case ev.Type == "resync":
			case ev.Agent == nil || ev.Agent.ID != a.ID:
				continue
			case ev.Type == "agent.changed":
				a = *ev.Agent
				continue
			case ev.Type != "agent.removed":
				continue
			}
			// Missed events, or the record was dropped: ask what is there now.
			if err := get(); err != nil {
				return err
			}
		case <-tick.C:
			if err := get(); err != nil {
				return err
			}
		}
	}
}

func joinStates(states []model.Activity) string {
	names := make([]string, len(states))
	for i, s := range states {
		names[i] = string(s)
	}
	return strings.Join(names, ", ")
}
