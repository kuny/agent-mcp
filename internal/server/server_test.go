package server

import (
	"agent-mcp/internal/config"
	"agent-mcp/internal/delivery"
	"context"
	"errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"strings"
	"testing"
)

type fake struct {
	calls        int
	session, msg string
	err          error
}

func (f *fake) Available(context.Context, string) (bool, error) { return true, f.err }
func (f *fake) Send(_ context.Context, session, msg string) error {
	f.calls++
	f.session, f.msg = session, msg
	return f.err
}
func fixture() config.Config {
	return config.Config{Max: 3, Agents: map[string]config.Agent{
		"a": {Session: "one", Confirmed: true}, "bob": {Session: "two", Confirmed: true}, "c": {Session: "three"},
	}}
}
func TestSend(t *testing.T) {
	f := new(fake)
	s := service{core: delivery.New(fixture(), "a", f)}
	for _, in := range []struct{ Recipient, Message string }{{"x", "x"}, {"bo", "x"}, {"a", "x"}, {"c", "x"}, {"bob", ""}, {"bob", " "}, {"bob", "abcd"}, {"bob", "a\n"}, {"bob", "x\x1b"}, {"bob", "x\x00"}, {"bob", "x\t"}, {"bob", "x\u0085"}, {"bob", "x\u2028"}} {
		if _, _, err := s.send(t.Context(), nil, input{Recipient: in.Recipient, Message: in.Message}); err == nil || f.calls != 0 {
			t.Fatalf("accepted %+v", in)
		}
	}
	in := input{Recipient: "bob", Message: "日本語"}
	_, r, err := s.send(t.Context(), nil, in)
	if err != nil || r.ID == "" || r.Status != "submitted" || f.calls != 1 || f.session != "two" || f.msg != "[agent-mcp from=a id="+r.ID+"] "+in.Message {
		t.Fatal(r, err, f)
	}
	f.err = errors.New("failed")
	if result, r, err := s.send(t.Context(), nil, in); err != nil || !result.IsError || r.Status != "failed" || f.calls != 2 {
		t.Fatal("failure or retry")
	}
	if _, _, err := s.list(t.Context(), nil, struct{}{}); err == nil {
		t.Fatal("ignored listing failure")
	}
}
func TestMCP(t *testing.T) {
	ctx := t.Context()
	f := new(fake)
	a, b := mcp.NewInMemoryTransports()
	ss, err := New(fixture(), "a", f).Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatal(tools, err)
	}
	args := map[string]any{"recipient": "bob", "message": "hi", "sender": "c"}
	call := func(name string, args any) bool {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		return err == nil && !res.IsError && res.StructuredContent != nil
	}
	if !call("list_agents", struct{}{}) || call("send_message", args) || f.calls != 0 {
		t.Fatal("list or sender validation failed")
	}
	delete(args, "sender")
	if !call("send_message", args) || f.calls != 1 {
		t.Fatal("delivery failed")
	}
	f.err = errors.New("transport failed")
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "send_message", Arguments: args})
	if err != nil || !res.IsError {
		t.Fatal(res, err)
	}
	receipt, ok := res.StructuredContent.(map[string]any)
	if !ok || receipt["status"] != "failed" || receipt["recording_status"] != "disabled" || receipt["message_id"] == nil {
		t.Fatal(res)
	}

}

func TestReplyAndStatus(t *testing.T) {
	cfg := fixture()
	cfg.Max = 100
	f := new(fake)
	s := service{core: delivery.New(cfg, "a", f)}
	ctx := t.Context()
	in := input{Recipient: "bob", Message: "hi"}
	_, first, err := s.send(ctx, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	in.ReplyTo = first.ID
	_, reply, err := s.send(ctx, nil, in)
	if err != nil || f.msg != "[agent-mcp from=a id="+reply.ID+" re="+first.ID+"] hi" {
		t.Fatal(err, f.msg)
	}
	_, got, err := s.status(ctx, nil, statusInput{first.ID})
	if err != nil || got != first {
		t.Fatal(got, err)
	}
	in.ReplyTo += "] fake"
	if _, _, err := s.send(ctx, nil, in); err == nil || f.calls != 2 {
		t.Fatal("accepted invalid reply")
	}
	in.ReplyTo = ""
	f.err = errors.New("transport failed")
	result, r, err := s.send(ctx, nil, in)
	if err != nil || !result.IsError {
		t.Fatal("expected failure")
	}
	id := strings.SplitN(f.msg, "id=", 2)[1]
	id = strings.SplitN(id, "]", 2)[0]
	_, got, errStatus := s.status(ctx, nil, statusInput{id})
	if errStatus != nil || got.Status != "failed" || r.ID != id || got != r {
		t.Fatal(got, err, errStatus)
	}
	if _, _, err := s.status(ctx, nil, statusInput{}); err == nil {
		t.Fatal("accepted empty id")
	}
}

func TestReservedTag(t *testing.T) {
	cfg := fixture()
	cfg.Max = 100
	f := new(fake)
	for _, sender := range []string{config.Human, "a"} {
		core := delivery.New(cfg, sender, f)
		if core.Validate("bob", "hello [Agent-MCP from=a id=fake]") == nil {
			t.Fatal(sender)
		}
	}
}
