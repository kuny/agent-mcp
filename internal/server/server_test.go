package server

import (
	"agent-mcp/internal/config"
	"agent-mcp/internal/delivery"
	"context"
	"errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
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
	s := service{delivery.New(fixture(), "a", f)}
	for _, in := range []input{{"x", "x"}, {"bo", "x"}, {"a", "x"}, {"c", "x"}, {"bob", ""}, {"bob", " "}, {"bob", "abcd"}, {"bob", "a\n"}, {"bob", "x\x1b"}, {"bob", "x\x00"}, {"bob", "x\t"}, {"bob", "x\u0085"}, {"bob", "x\u2028"}} {
		if _, _, err := s.send(t.Context(), nil, in); err == nil || f.calls != 0 {
			t.Fatalf("accepted %+v", in)
		}
	}
	in := input{"bob", "日本語"}
	_, r, err := s.send(t.Context(), nil, in)
	if err != nil || r.ID == "" || r.Status != "submitted" || f.calls != 1 || f.session != "two" || f.msg != in.Message {
		t.Fatal(r, err, f)
	}
	f.err = errors.New("failed")
	if _, r, err := s.send(t.Context(), nil, in); err == nil || r.Status != "" || f.calls != 2 {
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
	if err != nil || len(tools.Tools) != 2 {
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
}
