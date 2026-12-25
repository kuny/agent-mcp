package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

const fixture = `{"max_message_length":3,"agents":{
 "c":{"transport":"tmux","session":"three","direct_send_confirmed":true},
 "b":{"transport":"tmux","session":"two","direct_send_confirmed":true,"submit_delay_ms":80},
 "a":{"transport":"tmux","session":"one","direct_send_confirmed":true}
}}`

func setup(t *testing.T, cfg string) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	t.Setenv("FAIL", "")
	t.Setenv("MODE", "0")
	for name, data := range map[string]string{"config.json": cfg, "tmux": `#!/bin/sh
shift
case "$1" in
 list-panes) printf '11|%%1|0|0|one\n11|%%2|0|0|two\n11|%%3|0|%s|three\n' "${MODE:-0}" ;;
 send-keys)
   echo "$*" >> calls
   if [ "$4" = "-l" ]; then
     : > "$3.body"
     [ "$3" != "$FAIL" ] || exit 1
   else
     : > "$3.enter"
   fi ;;
 *) exit 1 ;;
esac
`} {
		if err := os.WriteFile(name, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
}

func check(t *testing.T, want int, args ...string) (string, string) {
	t.Helper()
	var out, diag bytes.Buffer
	if got := run(t.Context(), args, &out, &diag); got != want {
		t.Fatalf("%q: got %d want %d: %s", args, got, want, diag.String())
	}
	return out.String(), diag.String()
}
func calls(t *testing.T) string {
	data, err := os.ReadFile("calls")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func TestListAndSend(t *testing.T) {
	setup(t, fixture)
	t.Setenv("MODE", "1")
	out, _ := check(t, 0, "--config", "config.json", "list")
	if strings.Join(strings.Fields(out), " ") != "ID TRANSPORT AVAILABLE a tmux yes b tmux yes c tmux no" {
		t.Fatal(out)
	}
	var logs bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	out, _ = check(t, 0, "send", "a", "日本語")
	id := strings.TrimPrefix(strings.TrimSpace(out), "a: submitted\nmessage_id: ")
	if id == "" || !strings.Contains(logs.String(), "message_id="+id+" sender=human") || strings.Contains(logs.String(), "日本語") || calls(t) != "send-keys -t %1 -l -- 日本語\nsend-keys -t %1 Enter\n" {
		t.Fatal(out, logs.String(), calls(t))
	}
}

func TestRejected(t *testing.T) {
	setup(t, strings.Replace(fixture, `true,"submit_delay_ms"`, `false,"submit_delay_ms"`, 1))
	for _, args := range [][]string{{}, {"list", "extra"}, {"send"}, {"send", "--all"}, {"send", "a", "x", "y"}, {"send", "--bad", "x"}, {"--agent-id", "a", "send", "b", "x"}} {
		check(t, 2, args...)
	}
	check(t, 0, "--help")
	check(t, 1, "send", "--", "--all", "ok")
	for _, id := range []string{"unknown", "b", "human"} {
		check(t, 1, "send", id, "x")
	}
	for _, msg := range []string{"", " ", "日本語文", "a\n", "a\t", "a\x1b", "a\u2028"} {
		check(t, 1, "send", "a", msg)
	}
	out, diag := check(t, 1, "send", "--all", "ok")
	if out != "" || !strings.Contains(diag, "b: not_attempted") || !strings.Contains(diag, "Not attempted: 3") || calls(t) != "" {
		t.Fatal(out, diag, calls(t))
	}
}

func TestBroadcast(t *testing.T) {
	setup(t, fixture)
	check(t, 1, "send", "--all", "long")
	if calls(t) != "" {
		t.Fatal(calls(t))
	}
	out, _ := check(t, 0, "send", "--all", "ok")
	if out != "a: submitted\nb: submitted\nc: submitted\n\nSubmitted: 3\nFailed: 0\n" {
		t.Fatal(out)
	}
	var want string
	for _, id := range []string{"%1", "%2", "%3"} {
		want += "send-keys -t " + id + " -l -- ok\nsend-keys -t " + id + " Enter\n"
	}
	if calls(t) != want {
		t.Fatal(calls(t))
	}
	timestamp := func(name string) time.Time {
		f, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		return f.ModTime()
	}
	if timestamp("%2.enter").Sub(timestamp("%2.body")) < 75*time.Millisecond {
		t.Fatal("missing delay for b")
	}
}

func TestPartialFailure(t *testing.T) {
	setup(t, fixture)
	t.Setenv("FAIL", "%2")
	out, diag := check(t, 1, "send", "--all", "ok")
	if out != "a: submitted\n" || !strings.Contains(diag, "b: failed message_id=") || !strings.Contains(diag, "recording_status=disabled: tmux command failed\nc: not_attempted\n\nSubmitted: 1\nFailed: 1\nNot attempted: 1") || calls(t) != "send-keys -t %1 -l -- ok\nsend-keys -t %1 Enter\nsend-keys -t %2 -l -- ok\n" {
		t.Fatal(out, diag, calls(t))
	}
}

func TestCanceled(t *testing.T) {
	setup(t, fixture)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var buf bytes.Buffer
	if run(ctx, []string{"send", "--all", "ok"}, &buf, &buf) != 1 || calls(t) != "" {
		t.Fatal(buf.String())
	}
}

func TestBroadcastResultUnconfirmed(t *testing.T) {
	setup(t, fixture)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
read -r line || :
case "$line" in
 *message.requested*) printf '{"id":1,%s' "${line#?}" ;;
 *) exit 1 ;;
esac
`
	if err := os.WriteFile("store", []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := `{"event_store":{"enabled":true,"command":"` + dir + `/store","db":"` + dir + `/db"},` + fixture[1:]
	if err := os.WriteFile("config.json", []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	out, diag := check(t, 1, "send", "--all", "ok")
	if out != "" || !strings.Contains(diag, "a: submitted message_id=") || !strings.Contains(diag, "recording_status=unconfirmed") || !strings.Contains(diag, "Submitted: 1\nFailed: 0\nNot attempted: 2") || calls(t) != "send-keys -t %1 -l -- ok\nsend-keys -t %1 Enter\n" {
		t.Fatal(out, diag, calls(t))
	}
}
