package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"

	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/proto"
)

const updatesUsage = `lzr updates [-a] [--refresh] [--json]   check Claude Code and Codex (-a: all enabled hosts)
lzr update claude|codex|--all           apply available updates on the selected host
`

type hostUpdates struct {
	Host string `json:"host"`
	proto.UpdatesResult
	Error string `json:"error,omitempty"`
}

func cmdUpdates(ctx context.Context, cfg config.Config, args []string) error {
	for _, arg := range args {
		if arg != "-a" && arg != "--refresh" && arg != "--json" {
			return fmt.Errorf("usage: lzr updates [-a] [--refresh] [--json]")
		}
	}
	hosts := cfg.HostList()
	if !slices.Contains(args, "-a") {
		h, err := cliHost(cfg)
		if err != nil {
			return err
		}
		hosts = []config.NamedHost{h}
	}
	off := cfg.HostsOff()
	var rows []hostUpdates
	for _, h := range hosts {
		if off[h.Name] {
			continue
		}
		row := hostUpdates{Host: h.Name}
		c, err := connectHost(cfg, h)
		if err == nil {
			err = c.Call(ctx, "harness.updates", proto.UpdatesParams{Refresh: slices.Contains(args, "--refresh")}, &row.UpdatesResult)
			c.Close()
		}
		if err != nil {
			row.Error = err.Error()
		}
		rows = append(rows, row)
	}
	return printUpdates(stdout, rows, slices.Contains(args, "--json"))
}

func printUpdates(w io.Writer, rows []hostUpdates, asJSON bool) error {
	if asJSON {
		if err := json.NewEncoder(w).Encode(rows); err != nil {
			return err
		}
	}
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if !asJSON {
		fmt.Fprintln(t, "HOST\tPROFILE\tINSTALLED\tAVAILABLE\tMETHOD\tDETAIL")
	}
	failed := false
	for _, row := range rows {
		if row.Error != "" {
			failed = true
			if !asJSON {
				fmt.Fprintf(t, "%s\t-\t-\t-\t-\t%s\n", row.Host, row.Error)
			}
			continue
		}
		if asJSON {
			continue
		}
		for _, u := range row.Updates {
			available := u.Available
			if available != "" && !u.Outdated {
				available = "current"
			}
			fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\t%s\n", row.Host, u.Profile,
				orDash(u.Installed), orDash(available), u.Method, u.Detail)
		}
	}
	if err := t.Flush(); err != nil {
		return err
	}
	if failed {
		return fmt.Errorf("could not check every host")
	}
	return nil
}

func cmdUpdate(ctx context.Context, cfg config.Config, args []string) error {
	var p proto.UpdateParams
	switch {
	case slices.Equal(args, []string{"--all"}):
		p.All = true
	case len(args) == 1 && (args[0] == "claude" || args[0] == "codex"):
		p.Profile = args[0]
	default:
		return fmt.Errorf("usage: lzr update claude|codex|--all")
	}
	h, err := cliHost(cfg)
	if err != nil {
		return err
	}
	c, err := connectHost(cfg, h)
	if err != nil {
		return err
	}
	defer c.Close()
	var outcomes []proto.UpdateOutcome
	if err := c.Call(ctx, "harness.update", p, &outcomes); err != nil {
		return err
	}
	return printOutcomes(stdout, h.Name, outcomes)
}

func printOutcomes(w io.Writer, host string, outcomes []proto.UpdateOutcome) error {
	var err error
	for _, o := range outcomes {
		fmt.Fprintf(w, "%s %s: %s\n", host, o.Profile, o.Message)
		if o.Failed {
			err = fmt.Errorf("update failed on %s", host)
		}
	}
	return err
}
