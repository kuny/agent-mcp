package main

import (
	"agent-mcp/internal/config"
	"agent-mcp/internal/server"
	"agent-mcp/internal/tmux"
	"context"
	"flag"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"log"
)

func main() {
	path := flag.String("config", "", "JSON configuration file")
	sender := flag.String("agent-id", "", "registered sender ID")
	flag.Parse()
	if *path == "" || *sender == "" || flag.NArg() != 0 {
		flag.Usage()
		log.Fatal("expected --config and --agent-id")
	}
	cfg, err := config.Load(*path, *sender)
	if err != nil {
		log.Fatal(err)
	}
	if err := server.New(cfg, *sender, tmux.New(cfg.Agents)).Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
