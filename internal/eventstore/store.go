// Package eventstore talks only to the administrator-configured event-store CLI.
package eventstore

import (
	"agent-mcp/internal/config"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"time"
)

const source = "agent-mcp"
const timeout = 8 * time.Second // Allow for the CLI's five-second SQLite busy timeout.

type Data struct {
	Project   string `json:"project"`
	Sender    string `json:"sender"`
	MessageID string `json:"message_id"`
	Recipient string `json:"recipient"`
	Transport string `json:"transport"`
}

type event struct {
	ID     int64  `json:"id,omitempty"`
	Source string `json:"source"`
	Type   string `json:"type"`
	Data   Data   `json:"data"`
}

func run(ctx context.Context, c config.EventStore, input []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Command, append([]string{"--db", c.DB}, args...)...)
	cmd.WaitDelay = time.Second
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("event-store command failed")
	}
	return out, nil
}

func Append(ctx context.Context, c config.EventStore, kind string, data Data) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	want := event{Source: source, Type: kind, Data: data}
	input, err := json.Marshal(want)
	if err != nil {
		return err
	}
	out, err := run(ctx, c, input, "append")
	if err != nil {
		return err
	}
	var got event
	if json.Unmarshal(out, &got) != nil || got.ID <= 0 || got.Source != source || got.Type != kind || got.Data != data {
		return errors.New("invalid event-store acknowledgment")
	}
	return nil
}

// Lookup accepts only a matching request followed by its delivery result.
func Lookup(ctx context.Context, c config.EventStore, sender, id string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var after int64
	var request Data
	const limit = 256
	for {
		out, err := run(ctx, c, nil, "query", "--source", source, "--after-id", strconv.FormatInt(after, 10), "--limit", strconv.Itoa(limit))
		if err != nil {
			return "", err
		}
		dec := json.NewDecoder(bytes.NewReader(out))
		for i := 0; i < limit; i++ {
			var e event
			err := dec.Decode(&e)
			if err == io.EOF {
				if request.MessageID != "" {
					return "unknown", nil
				}
				return "", nil
			}
			if err != nil || e.ID <= after || e.Source != source {
				return "", errors.New("invalid event-store query response")
			}
			after = e.ID
			d := e.Data
			if d.Project != c.Project || d.Sender != sender || d.MessageID != id || d.Recipient == "" || d.Transport == "" {
				continue
			}
			if e.Type == "message.requested" {
				request = d
				continue
			}
			if request == d {
				switch e.Type {
				case "message.not_attempted":
					return "not_attempted", nil
				case "message.sent":
					return "submitted", nil
				case "message.failed":
					return "failed", nil
				}
			}
		}
	}
}
