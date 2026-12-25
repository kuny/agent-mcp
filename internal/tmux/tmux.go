package tmux

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"agent-mcp/internal/config"
	"agent-mcp/internal/delivery"
)

type destination struct {
	delay time.Duration
}

func New(agents map[string]config.Agent) Transport {
	t := Transport{destinations: make(map[string]*destination)}
	for _, a := range agents {
		t.destinations[a.Session] = &destination{delay: time.Duration(a.SubmitDelayMS) * time.Millisecond}
	}
	return t
}

type Transport struct {
	destinations map[string]*destination
	command      func(context.Context, ...string) (string, error)
	Socket       string // Empty selects the caller's tmux server.
}

func (t Transport) run(ctx context.Context, args ...string) (string, error) {
	if t.command != nil {
		return t.command(ctx, args...)
	}
	body := args[0] == "send-keys" && len(args) > 3 && args[3] == "-l"
	if t.Socket != "" {
		args = append([]string{"-S", t.Socket}, args...)
	}
	args = append([]string{"-u"}, args...)
	cmd := exec.CommandContext(ctx, "tmux", args...)
	out, err := cmd.Output()
	if err != nil && cmd.Process == nil && body {
		if ctx.Err() != nil {
			return "", delivery.BeforeInput(ctx.Err())
		}
		return "", delivery.BeforeInput(errors.New("tmux command could not start"))
	}
	if err != nil {
		return "", errors.New("tmux command failed")
	}
	return string(out), nil
}

type pane struct {
	server, number uint64
	id             string
}

// Keep the free-form name last so embedded separators remain literal.
var listing = regexp.MustCompile(`^([1-9][0-9]*)[|]%(0|[1-9][0-9]*)[|]([01])[|]([01])[|]([^[:cntrl:]]+)\n$`)

func (t Transport) resolve(ctx context.Context, session string) (pane, error) {
	out, err := t.run(ctx, "list-panes", "-a", "-F", "#{pid}|#{pane_id}|#{pane_dead}|#{pane_in_mode}|#{session_name}")
	if err != nil {
		return pane{}, err
	}
	var found pane
	var server uint64
	for line := range strings.Lines(out) {
		f := listing.FindStringSubmatch(line)
		if f == nil {
			return pane{}, errors.New("invalid tmux pane listing")
		}
		pid, e := strconv.ParseUint(f[1], 10, 32)
		number, nerr := strconv.ParseUint(f[2], 10, 32)
		if e != nil || nerr != nil || server != 0 && server != pid {
			return pane{}, errors.New("invalid tmux pane identity")
		}
		server = pid
		if f[5] != session {
			continue
		}
		if found.id != "" || f[3] != "0" || f[4] != "0" {
			return pane{}, nil
		}
		found = pane{pid, number, "%" + f[2]}
	}
	return found, nil
}

func (t Transport) Available(ctx context.Context, session string) (bool, error) {
	p, err := t.resolve(ctx, session)
	return p.id != "", err
}

func sendArgs(id, msg string) []string {
	// tmux interprets a trailing semicolon as a command separator even in argv.
	if strings.HasSuffix(msg, ";") {
		msg = strings.TrimSuffix(msg, ";") + "\\;"
	}
	return []string{"send-keys", "-t", id, "-l", "--", msg}
}

func (t Transport) Send(ctx context.Context, session, msg string) error {
	target, err := t.resolve(ctx, session)
	if err != nil {
		return delivery.BeforeInput(err)
	}
	if target.id == "" {
		return delivery.BeforeInput(errors.New("no unique available pane"))
	}
	lock, err := delivery.LockPane(ctx, target.server, target.number)
	if err != nil {
		return delivery.BeforeInput(err)
	}
	defer lock.Close()
	check, err := t.resolve(ctx, session)
	if err != nil {
		return delivery.BeforeInput(err)
	}
	if check != target {
		return delivery.BeforeInput(errors.New("destination pane changed or unavailable"))
	}
	var delay time.Duration
	if dest := t.destinations[session]; dest != nil {
		delay = dest.delay
	}
	if err := ctx.Err(); err != nil {
		return delivery.BeforeInput(err)
	}
	id := target.id
	if _, err := t.run(ctx, sendArgs(id, msg)...); err != nil {
		return err
	}
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	current, err := t.resolve(ctx, session)
	if err != nil {
		return err
	}
	if current != target {
		return errors.New("destination pane changed or unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = t.run(ctx, "send-keys", "-t", id, "Enter")
	return err
}
