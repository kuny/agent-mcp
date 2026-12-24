package server

import (
	"context"

	"agent-mcp/internal/config"
	"agent-mcp/internal/delivery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type service struct{ core delivery.Service }
type list struct {
	Agents []delivery.Entry `json:"agents"`
}
type input struct {
	Recipient string `json:"recipient"`
	Message   string `json:"message"`
}

func New(cfg config.Config, sender string, t delivery.Transport) *mcp.Server {
	s := service{delivery.New(cfg, sender, t)}
	srv := mcp.NewServer(&mcp.Implementation{Name: "agent-mcp", Version: "0.1.0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "list_agents", Description: "List registered agents. Availability does not imply readiness or permission."}, s.list)
	mcp.AddTool(srv, &mcp.Tool{Name: "send_message", Description: "Submit one line to a confirmed agent via direct terminal input. Never retry automatically."}, s.send)
	return srv
}
func (s service) list(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, list, error) {
	agents, err := s.core.List(ctx)
	return nil, list{Agents: agents}, err
}
func (s service) send(ctx context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, delivery.Receipt, error) {
	r, err := s.core.Send(ctx, in.Recipient, in.Message)
	return nil, r, err
}
