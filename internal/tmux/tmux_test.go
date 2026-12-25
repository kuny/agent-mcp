package tmux

import (
	"agent-mcp/internal/config"
	"agent-mcp/internal/delivery"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
	for _, locale := range []string{"C", "en_US.UTF-8", ""} {
		t.Run("locale="+locale, func(t *testing.T) {
			for _, v := range os.Environ() {
				k, _, _ := strings.Cut(v, "=")
				if k == "LANG" || strings.HasPrefix(k, "LC_") {
					t.Setenv(k, "")
					os.Unsetenv(k)
				}
			}
			if locale != "" {
				t.Setenv("LC_ALL", locale)
			}
			testDelivery(t)
		})
	}
}
func testDelivery(t *testing.T) {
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
	run("new-session", "-d", "-s", "receiver|x", "/usr/bin/tee", file)
	defer run("kill-server")
	if ok, err := tr.Available(ctx, "receiver|x"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if tr.Send(ctx, "receiv", "partial") == nil {
		t.Fatal("partial match")
	}
	want := ""
	for _, msg := range []string{"-t %1 ; $(echo hi) 日本語;", ";", "a\\;", "Enter", "#{pane_id}"} {
		if err := tr.Send(ctx, "receiver|x", msg); err != nil {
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
	run("split-window", "-d", "-t", "receiver|x", "/bin/cat")
	if tr.Send(ctx, "receiver|x", "ambiguous") == nil {
		t.Fatal("multiple panes")
	}
}

func TestSubmit(t *testing.T) {
	const available = "12|%2|0|0|receiver\n"
	for _, tc := range []struct {
		name, listing              string
		bodyFails, cancel, success bool
	}{
		{"submitted", available, false, false, true},
		{"body failure", available, true, false, false},
		{"cancelled", available, false, true, false},
		{"missing", "", false, false, false},
		{"changed", "12|%3|0|0|receiver\n", false, false, false},
		{"copy mode", "12|%2|0|1|receiver\n", false, false, false},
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
						if len(calls) <= 2 {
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
				core := delivery.New(config.Config{Max: 10, Agents: map[string]config.Agent{"agent": {Session: "receiver", Confirmed: true}}}, config.Human, tr)
				r, err := core.Send(ctx, "agent", "hello")
				if !tc.success && r.Status != "failed" {
					t.Fatal(r)
				}
				want := []string{"resolve", "resolve", "body"}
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

func TestInvalidListing(t *testing.T) {
	for _, line := range []string{"bad", "1|%2|0|0|receiver", "1|bad|0|0|receiver\n", "1|%2|?|0|receiver\n", "1|%2|0|0|receiver\ninvalid\n"} {
		tr := Transport{command: func(_ context.Context, args ...string) (string, error) {
			if args[0] != "list-panes" {
				t.Fatal(args)
			}
			return line, nil
		}}
		if ok, err := tr.Available(t.Context(), "receiver"); ok || err == nil {
			t.Fatal(line)
		}
	}
}

func TestProcessSender(t *testing.T) {
	path := os.Getenv("AGENT_TEST_CFG")
	if path == "" {
		return
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	tr := New(cfg.Agents)
	tr.Socket = filepath.Join(filepath.Dir(path), "sock")
	r, err := delivery.New(cfg, config.Human, tr).Send(t.Context(), "target", filepath.Base(path))
	if err != nil || r.Status != "submitted" {
		t.Fatal(r, err)
	}
}

func TestProcesses(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	dir, err := os.MkdirTemp("/tmp", "agent-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	tr := Transport{Socket: filepath.Join(dir, "sock")}
	ctx := t.Context()
	run := func(args ...string) string {
		out, e := tr.run(ctx, append([]string{"-f", "/dev/null"}, args...)...)
		if e != nil {
			t.Fatal(args, e)
		}
		return out
	}
	run("new-session", "-d", "-s", "one", "/usr/bin/tee", filepath.Join(dir, "one"))
	defer run("kill-server")
	run("new-session", "-d", "-s", "two", "/usr/bin/tee", filepath.Join(dir, "two"))
	start := func(name, session string, delay int) *exec.Cmd {
		path := filepath.Join(dir, name)
		raw := fmt.Sprintf(`{"agents":{"target":{"transport":"tmux","session":%q,"direct_send_confirmed":true,"submit_delay_ms":%d}}}`, session, delay)
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProcessSender$")
		cmd.Env = append(os.Environ(), "AGENT_TEST_CFG="+path, "GORACE=atexit_sleep_ms=0")
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill() })
		return cmd
	}
	waitFor := func(session, body string) {
		deadline := time.Now().Add(4 * time.Second)
		for !strings.Contains(run("capture-pane", "-p", "-t", session), body) {
			if time.Now().After(deadline) {
				t.Fatal(body)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	first := start("first", "one", 700)
	waitFor("one", "first")
	second := start("second", "one", 0)
	for _, c := range []*exec.Cmd{first, second} {
		if err := c.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "one")); string(b) != "first\nsecond\n" {
		t.Fatalf("%q", b)
	}
	holder := start("holder", "one", 10000)
	waitFor("one", "holder")
	if err := start("other", "two", 0).Wait(); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(filepath.Join(dir, "holder"))
	if err != nil {
		t.Fatal(err)
	}
	core := delivery.New(cfg, config.Human, tr)
	for _, cancelEarly := range []bool{true, false} {
		limited, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		want := context.DeadlineExceeded
		if cancelEarly {
			time.AfterFunc(40*time.Millisecond, cancel)
			want = context.Canceled
		}
		r, err := core.Send(limited, "target", "blocked")
		cancel()
		if !errors.Is(err, want) || r.Status != "not_attempted" || r.RecordingStatus != "disabled" {
			t.Fatal(err)
		}
	}
	if strings.Contains(run("capture-pane", "-p", "-t", "one"), "blocked") {
		t.Fatal("unlocked input")
	}
	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	holder.Wait()
	target, err := tr.resolve(ctx, "one")
	if err != nil || target.id == "" {
		t.Fatal(target, err)
	}
	lock, err := delivery.LockPane(ctx, target.server, target.number)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
}
