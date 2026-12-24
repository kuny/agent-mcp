package tmux

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

type Transport struct {
	Socket string // Empty selects the caller's tmux server.
}

func (t Transport) run(ctx context.Context, args ...string) (string, error) {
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
	return []string{"send-keys", "-t", id, "-l", "--", msg, ";", "send-keys", "-t", id, "Enter"}
}

func (t Transport) Send(ctx context.Context, session, msg string) error {
	id, err := t.resolve(ctx, session)
	if err != nil {
		return err
	}
	if id == "" {
		return errors.New("no unique available pane")
	}
	_, err = t.run(ctx, sendArgs(id, msg)...)
	return err
}
