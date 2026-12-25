package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"

	"agent-mcp/internal/config"
	"agent-mcp/internal/delivery"
	"agent-mcp/internal/tmux"
)

const usage = `Usage:
  agentctl [--config FILE] list
  agentctl [--config FILE] send [--] ID MESSAGE
  agentctl [--config FILE] send --all MESSAGE

FILE defaults to config.json. Check every receiving pane before sending.
Broadcast stops on the first delivery error and cannot be rolled back.`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, out, diag io.Writer) int {
	flags := flag.NewFlagSet("agentctl", flag.ContinueOnError)
	flags.SetOutput(diag)
	path := flags.String("config", "config.json", "configuration file")
	flags.Usage = func() {}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(out, usage)
			return 0
		}
		return 2
	}
	args = flags.Args()
	list := len(args) == 1 && args[0] == "list"
	literal := len(args) == 4 && args[0] == "send" && args[1] == "--"
	if literal {
		args = []string{"send", args[2], args[3]}
	}
	send := len(args) == 3 && args[0] == "send" && args[1] != "" &&
		(literal || args[1] == "--all" || !strings.HasPrefix(args[1], "-"))
	if *path == "" || (!list && !send) {
		fmt.Fprintln(diag, usage)
		return 2
	}
	cfg, err := config.LoadConfig(*path)
	if err != nil {
		fmt.Fprintln(diag, err)
		return 1
	}
	core := delivery.New(cfg, config.Human, tmux.New(cfg.Agents))
	switch {
	case list:
		agents, err := core.List(ctx)
		if err != nil {
			fmt.Fprintln(diag, err)
			return 1
		}
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tTRANSPORT\tAVAILABLE")
		for _, a := range agents {
			available := "no"
			if a.Available {
				available = "yes"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", a.ID, cfg.Agents[a.ID].Transport, available)
		}
		if err := w.Flush(); err != nil {
			fmt.Fprintln(diag, err)
			return 1
		}
	case !literal && args[1] == "--all":
		return broadcast(ctx, core, args[2], out, diag)
	default:
		receipt, err := core.Send(ctx, args[1], args[2])
		if err != nil {
			if receipt.Status == "not_attempted" {
				fmt.Fprintf(diag, "%s: %v\n", args[1], err)
			} else if receipt.Status == "submitted" {
				fmt.Fprintf(diag, "%s: submitted message_id=%s: %v\n", args[1], receipt.ID, err)
			} else {
				fmt.Fprintf(diag, "%s: failed: %v\n", args[1], err)
			}
			return 1
		}
		fmt.Fprintf(out, "%s: %s\nmessage_id: %s\n", args[1], receipt.Status, receipt.ID)
	}
	return 0
}

func broadcast(ctx context.Context, core delivery.Service, message string, out, diag io.Writer) int {
	ids := core.IDs()
	if len(ids) == 0 {
		fmt.Fprintln(diag, "no registered agents")
		return 1
	}
	failures := make(map[string]error)
	for _, id := range ids {
		if err := core.Validate(id, message); err != nil {
			failures[id] = err
		}
	}
	submitted := 0
	recordingFailed := false
	for _, id := range ids {
		if len(failures) == 0 && !recordingFailed {
			r, err := core.Send(ctx, id, message)
			if r.Status == "not_attempted" {
				recordingFailed = true
				fmt.Fprintf(diag, "%s: %v\n", id, err)
				continue
			}
			if err != nil && r.Status == "submitted" {
				submitted++
				recordingFailed = true
				fmt.Fprintf(diag, "%s: submitted message_id=%s: %v\n", id, r.ID, err)
				continue
			}
			if err != nil {
				failures[id] = err
			} else {
				submitted++
				fmt.Fprintf(out, "%s: submitted\n", id)
				continue
			}
		}
		if err := failures[id]; err != nil {
			fmt.Fprintf(diag, "%s: failed: %v\n", id, err)
		} else {
			fmt.Fprintf(diag, "%s: not_attempted\n", id)
		}
	}
	if len(failures) > 0 || recordingFailed {
		fmt.Fprintf(diag, "\nSubmitted: %d\nFailed: %d\nNot attempted: %d\n", submitted, len(failures), len(ids)-submitted-len(failures))
		return 1
	}
	fmt.Fprintf(out, "\nSubmitted: %d\nFailed: 0\n", submitted)
	return 0
}
