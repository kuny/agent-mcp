package server

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"agent-mcp/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Transport interface {
	Available(context.Context, string) (bool, error)
	Send(context.Context, string, string) error
}
type service struct {
	cfg       config.Config
	sender    string
	transport Transport
}
type entry struct {
	ID        string `json:"id"`
	Available bool   `json:"available"`
}
type list struct {
	Agents []entry `json:"agents"`
}
type input struct {
	Recipient string `json:"recipient"`
	Message   string `json:"message"`
}
type receipt struct {
	ID     string `json:"message_id"`
	Status string `json:"status"`
}

func New(cfg config.Config, sender string, t Transport) *mcp.Server {
	s := service{cfg, sender, t}
	srv := mcp.NewServer(&mcp.Implementation{Name: "agent-mcp", Version: "0.1.0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "list_agents", Description: "List registered agents. Availability does not imply readiness or permission."}, s.list)
	mcp.AddTool(srv, &mcp.Tool{Name: "send_message", Description: "Submit one line to a confirmed agent via direct terminal input. Never retry automatically."}, s.send)
	return srv
}
func (s service) list(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, list, error) {
	var out list
	for _, id := range slices.Sorted(maps.Keys(s.cfg.Agents)) {
		ok, err := s.transport.Available(ctx, s.cfg.Agents[id].Session)
		if err != nil {
			return nil, list{}, err
		}
		out.Agents = append(out.Agents, entry{id, ok})
	}
	return nil, out, nil
}
func (s service) send(ctx context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, receipt, error) {
	id := rand.Text()
	n := utf8.RuneCountInString(in.Message)
	status := "rejected"
	defer func() {
		slog.Info("send_message", "message_id", id, "sender", s.sender, "recipient", in.Recipient, "length", n, "result", status)
	}()
	a, ok := s.cfg.Agents[in.Recipient]
	switch {
	case !ok:
		return nil, receipt{}, errors.New("unknown recipient")
	case in.Recipient == s.sender:
		return nil, receipt{}, errors.New("cannot send to self")
	case !a.Confirmed:
		return nil, receipt{}, errors.New("direct delivery not confirmed")
	case strings.TrimSpace(in.Message) == "":
		return nil, receipt{}, errors.New("empty message")
	case n > s.cfg.Max:
		return nil, receipt{}, errors.New("message too long")
	case strings.IndexFunc(in.Message, unicode.IsControl) >= 0 || strings.ContainsAny(in.Message, "\u2028\u2029"):
		return nil, receipt{}, errors.New("control characters or line breaks prohibited")
	}
	status = "failed"
	if err := s.transport.Send(ctx, a.Session, in.Message); err != nil {
		return nil, receipt{}, err
	}
	status = "submitted"
	return nil, receipt{id, status}, nil
}
