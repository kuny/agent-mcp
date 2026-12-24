package tmux

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestArgs(t *testing.T) {
	if !slices.Equal(sendArgs("%2", "-x ;"), []string{"send-keys", "-t", "%2", "-l", "--", "-x \\;", ";", "send-keys", "-t", "%2", "Enter"}) {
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
