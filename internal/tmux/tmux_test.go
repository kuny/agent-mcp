package tmux

import (
	"agent-mcp/internal/config"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestArgs(t *testing.T) {
	if !slices.Equal(sendArgs("%2", "-x ;"), []string{"send-keys", "-t", "%2", "-l", "--", "-x \\;"}) {
		t.Fatal("unsafe command arguments")
	}
}
func TestDelivery(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	dir, err := os.MkdirTemp("/tmp", "agent-mcp-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	tr := Transport{Socket: filepath.Join(dir, "sock")}
	ctx := t.Context()
	run := func(args ...string) {
		cmd := exec.Command("tmux", append([]string{"-S", tr.Socket, "-f", "/dev/null"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	file := filepath.Join(dir, "received")
	run("new-session", "-d", "-s", "receiver", "/usr/bin/tee", file)
	defer run("kill-server")
	if ok, err := tr.Available(ctx, "receiver"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if tr.Send(ctx, "receiv", "partial") == nil {
		t.Fatal("partial match")
	}
	want := ""
	for _, msg := range []string{"-t %1 ; $(echo hi) 日本語;", ";", "a\\;", "Enter", "#{pane_id}"} {
		if err := tr.Send(ctx, "receiver", msg); err != nil {
			t.Fatal(err)
		}
		want += msg + "\n"
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		data, _ := os.ReadFile(file)
		if string(data) == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %q want %q", data, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
	run("split-window", "-d", "-t", "receiver", "/bin/cat")
	if tr.Send(ctx, "receiver", "ambiguous") == nil {
		t.Fatal("multiple panes")
	}
}

func TestSubmit(t *testing.T) {
	const available = "receiver\t%2\t0\t0\n"
	for _, tc := range []struct {
		name, listing              string
		bodyFails, cancel, success bool
	}{
		{"submitted", available, false, false, true},
		{"body failure", available, true, false, false},
		{"cancelled", available, false, true, false},
		{"missing", "", false, false, false},
		{"changed", "receiver\t%3\t0\t0\n", false, false, false},
		{"copy mode", "receiver\t%2\t0\t1\n", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tr := New(map[string]config.Agent{"agent": {Session: "receiver", SubmitDelayMS: 500}})
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var calls []string
				var start time.Time
				tr.command = func(_ context.Context, args ...string) (string, error) {
					switch {
					case args[0] == "list-panes":
						calls = append(calls, "resolve")
						if len(calls) == 1 {
							return available, nil
						}
						if time.Since(start) != 500*time.Millisecond {
							t.Fatal("wrong delay")
						}
						return tc.listing, nil
					case slices.Equal(args, sendArgs("%2", "hello")):
						calls = append(calls, "body")
						if tc.bodyFails {
							return "", errors.New("failed")
						}
						start = time.Now()
						if tc.cancel {
							time.AfterFunc(100*time.Millisecond, cancel)
						}
					case slices.Equal(args, []string{"send-keys", "-t", "%2", "Enter"}):
						calls = append(calls, "enter")
					default:
						t.Fatal(args)
					}
					return "", nil
				}
				err := tr.Send(ctx, "receiver", "hello")
				want := []string{"resolve", "body"}
				if !tc.bodyFails && !tc.cancel {
					want = append(want, "resolve")
				}
				if tc.success {
					want = append(want, "enter")
				}
				if !slices.Equal(calls, want) || (err == nil) != tc.success || tc.cancel && (!errors.Is(err, context.Canceled) || time.Since(start) != 100*time.Millisecond) {
					t.Fatal(calls, err)
				}
			})
		})
	}
}
