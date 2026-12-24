package tmux

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"

	"agent-mcp/internal/config"
)

type destination struct {
	delay time.Duration
	busy  sync.Mutex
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
	if t.Socket != "" {
		args = append([]string{"-S", t.Socket}, args...)
	}
	out, err := exec.CommandContext(ctx, "tmux", args...).Output()
	if err != nil {
		return "", errors.New("tmux command failed")
	}
	return string(out), nil
}

func (t Transport) resolve(ctx context.Context, session string) (string, error) {
	out, err := t.run(ctx, "list-panes", "-a", "-F", "#{session_name}\t#{pane_id}\t#{pane_dead}\t#{pane_in_mode}")
	if err != nil {
		return "", err
	}
	var id string
	for line := range strings.Lines(out) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(fields) != 4 {
			return "", errors.New("invalid tmux pane listing")
		}
		if fields[0] != session {
			continue
		}
		if id != "" || fields[2] != "0" || fields[3] != "0" {
			return "", nil
		}
		id = fields[1]
	}
	return id, nil
}

func (t Transport) Available(ctx context.Context, session string) (bool, error) {
	id, err := t.resolve(ctx, session)
	return id != "", err
}

func sendArgs(id, msg string) []string {
	// tmux interprets a trailing semicolon as a command separator even in argv.
	if strings.HasSuffix(msg, ";") {
		msg = strings.TrimSuffix(msg, ";") + "\\;"
	}
	return []string{"send-keys", "-t", id, "-l", "--", msg}
}

func (t Transport) Send(ctx context.Context, session, msg string) error {
	// Avoid interleaving two bodies before the first Enter.
	var delay time.Duration
	if dest := t.destinations[session]; dest != nil {
		if !dest.busy.TryLock() {
			return errors.New("delivery already in progress")
		}
		defer dest.busy.Unlock()
		delay = dest.delay
	}
	id, err := t.resolve(ctx, session)
	if err != nil {
		return err
	}
	if id == "" {
		return errors.New("no unique available pane")
	}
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
	if current != id {
		return errors.New("destination pane changed or unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = t.run(ctx, "send-keys", "-t", id, "Enter")
	return err
}
