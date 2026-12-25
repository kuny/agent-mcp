package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-mcp/internal/config"
	"agent-mcp/internal/delivery"
)

func storeConfig(t *testing.T, dir, command, db string) config.Config {
	t.Helper()
	path := filepath.Join(dir, "config.json")
	raw := fmt.Sprintf(`{"agents":{"a":{"session":"one","transport":"tmux"},"bob":{"session":"two","transport":"tmux","direct_send_confirmed":true}},"event_store":{"enabled":true,"command":%q,"db":%q}}`, command, db)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, "a")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestEventStoreFailures(t *testing.T) {
	const rejectResult = `read -r line || :
 case "$line" in
 *message.requested*) printf '{"id":1,%s' "${line#?}" ;;
 *) exit 1 ;;
 esac`
	for _, tc := range []struct {
		name, script, want string
		calls              int
	}{
		{"missing", "", "not_attempted", 0},
		{"invalid acknowledgment", "exit 0", "not_attempted", 0},
		{"timeout", "exec sleep 10", "not_attempted", 0},
		{"post-send", rejectResult, "submitted", 1},
		{"post-failure", rejectResult, "failed", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cmd := filepath.Join(dir, "store")
			if tc.script != "" {
				if err := os.WriteFile(cmd, []byte("#!/bin/sh\n"+tc.script+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			cfg := storeConfig(t, dir, cmd, filepath.Join(dir, "events"))
			f := new(fake)
			if tc.name == "post-failure" {
				f.err = errors.New("failed")
			}
			s := service{core: delivery.New(cfg, "a", f)}
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			res, r, err := s.send(ctx, nil, input{Recipient: "bob", Message: "secret"})
			if err != nil || f.calls != tc.calls || r.ID == "" || r.RecordingStatus != "unconfirmed" || r != s.recent[0] || res.IsError != (tc.want != "submitted") || r.Status != tc.want {
				t.Fatal(r, res, err)
			}
		})
	}
}

func TestEventStoreCLI(t *testing.T) {
	cmd := os.Getenv("EVENT_STORE_BIN")
	if cmd == "" {
		t.Skip("set EVENT_STORE_BIN to the absolute event-store executable path")
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "events.db")
	cfg := storeConfig(t, dir, cmd, db)
	ctx := t.Context()
	f := new(fake)
	core := delivery.New(cfg, "a", f)
	if _, err := core.Send(ctx, "a", "invalid"); err == nil {
		t.Fatal("invalid request")
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatal("unexpected append")
	}
	bad := cfg
	bad.EventStore.DB = dir
	if _, err := delivery.New(bad, "a", f).Send(ctx, "bob", "secret"); err == nil || f.calls != 0 {
		t.Fatal("write failure", err)
	}
	type result struct {
		r      delivery.Receipt
		err    error
		failed bool
	}
	results := make(chan result, 4)
	for i := range 4 {
		go func() {
			tr := new(fake)
			if i%2 == 1 {
				tr.err = errors.New("private diagnostic")
			}
			r, err := delivery.New(cfg, "a", tr).Send(ctx, "bob", "secret")
			results <- result{r, err, tr.err != nil}
		}()
	}
	restarted := service{core: delivery.New(storeConfig(t, dir, cmd, db), "a", f)}
	other := storeConfig(t, t.TempDir(), cmd, db)
	seen := map[string]bool{}
	for range 4 {
		x := <-results
		id := x.r.ID
		if (x.err != nil) != x.failed || seen[id] || id == "" {
			t.Fatal(x)
		}
		seen[id] = true
		_, got, err := restarted.status(ctx, nil, statusInput{id})
		if err != nil || got != x.r || (got.Status == "failed") != x.failed {
			t.Fatal(got, err, x)
		}
		for _, c := range []delivery.Service{delivery.New(other, "a", f), delivery.New(cfg, "bob", f)} {
			if _, err := c.StoredReceipt(ctx, id); err == nil {
				t.Fatal("cross-scope read")
			}
		}
	}
	limited, cancel := context.WithCancel(ctx)
	defer cancel()
	deferred := delivery.New(cfg, "a", cancelTransport{new(fake), cancel})
	r, sendErr := deferred.Send(limited, "bob", "secret")
	_, restored, lookupErr := restarted.status(ctx, nil, statusInput{r.ID})
	if !errors.Is(sendErr, context.Canceled) || lookupErr != nil || restored != r || r.Status != "not_attempted" || r.RecordingStatus != "confirmed" {
		t.Fatal(r, restored, sendErr, lookupErr)
	}
	out, err := exec.Command(cmd, "--db", db, "query").Output()
	raw := string(out)
	if err != nil || strings.Count(raw, "message.requested") != 5 || strings.Count(raw, "message.not_attempted") != 1 || strings.Count(raw, "message.sent") != 2 || strings.Count(raw, "message.failed") != 2 || strings.Contains(raw, "secret") || strings.Contains(raw, "private diagnostic") || strings.Contains(raw, dir) {
		t.Fatal(raw, err)
	}
}

func TestIncompleteHistory(t *testing.T) {
	dir := t.TempDir()
	cmd := filepath.Join(dir, "store")
	cfg := storeConfig(t, dir, cmd, filepath.Join(dir, "events"))
	id := strings.Repeat("A", 26)
	// Split the request and result across two query pages.
	script := fmt.Sprintf(`#!/bin/sh
emit() {
 printf '{"id":%%s,"source":"agent-mcp","type":"message.%%s","data":{"project":"%s","sender":"a","message_id":"%s","recipient":"bob","transport":"tmux"}}\n' "$1" "$2"
}
case "$7" in
 0)
 i=1
 while [ "$i" -lt 256 ]; do emit "$i" sent; i=$((i+1)); done
 emit 256 requested ;;
 256) TAIL ;;
 *) exit 1 ;;
esac
`, cfg.EventStore.Project, id)
	core := delivery.New(cfg, "a", new(fake))
	for _, complete := range []bool{false, true} {
		tail := ":"
		if complete {
			tail = "emit 257 sent"
		}
		if err := os.WriteFile(cmd, []byte(strings.Replace(script, "TAIL", tail, 1)), 0700); err != nil {
			t.Fatal(err)
		}
		r, err := core.StoredReceipt(t.Context(), id)
		if complete && (err != nil || r.Status != "submitted") || !complete && (err != nil || r.Status != "unknown" || r.RecordingStatus != "unconfirmed") {
			t.Fatal(r, err)
		}
	}
}

type cancelTransport struct {
	*fake
	cancel context.CancelFunc
}

func (tr cancelTransport) Send(ctx context.Context, _, _ string) error {
	tr.cancel()
	return delivery.BeforeInput(ctx.Err())
}
