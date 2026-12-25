# MCP server for inter-agent communication

[日本語](spec.ja.md)

## 1. Purpose

Build an MCP server that lets AI agents such as Claude Code and Codex CLI send messages to each other.

Provide communication capabilities for existing agents. Developing agents or a multi-agent framework is outside the scope of this project.

## 2. Design principles

- Implement the server in Go.
- Use stdio for MCP transport.
- Use existing AI agents.
- Use tmux for initial message delivery.
- Separate the MCP interface from the delivery mechanism.
- Provide no GUI.
- Do not use LLM APIs.
- Start with the minimum necessary features.
- Prefer the official Go SDK for MCP and verify compatibility with the current specification.

## 3. Architecture

```text
Claude Code
    |
    | MCP
    v
Communication MCP Server
    |
    | Transport Interface
    v
Tmux Transport
    |
    v
Codex CLI
```

Assume Claude Code and Codex CLI are already running in separate tmux sessions.

The MCP server does not start, stop, or otherwise manage agent lifecycles.

## 4. MCP tools

### 4.1 list_agents

List agents available for communication.

Input

```json
{}
```

Example output

```json
{
  "agents": [
    {
      "id": "claude",
      "available": true
    },
    {
      "id": "codex",
      "available": true
    }
  ]
}
```

`available` indicates that the registered destination exists. The agent may still be unable to respond.

### 4.2 send_message

Send a message to the specified agent.

Input

```json
{
  "recipient": "claude",
  "message": "Please review the design proposal."
}
```

Example output

```json
{
  "message_id": "019...",
  "status": "submitted",
  "recording_status": "disabled"
}
```

`submitted` indicates that the delivery operation succeeded. It does not guarantee that the recipient understood the message or started processing it.

Determine the sender from the MCP server's startup configuration. Do not accept a sender argument in the tool.

## 5. Configuration file

Manage the agents that can communicate through the configuration file.

```json
{
  "agents": {
    "claude": {
      "transport": "tmux",
      "session": "claude"
    },
    "codex": {
      "transport": "tmux",
      "session": "codex"
    }
  }
}
```

The initial implementation assumes one pane per session.

Specify the sender in the MCP server's startup arguments.

```sh
agent-mcp --config config.json --agent-id codex
```

An administrator manages the configuration file. Agents cannot change registrations through the server.

Allow for a separate MCP server process per sender.

## 6. Transport interface

Keep tmux details separate from MCP tool implementations.

Conceptual interface

```go
type Transport interface {
    Available(ctx context.Context, recipient string) (bool, error)

    Send(ctx context.Context, recipient string, message string) error
}
```

Adjust concrete arguments and types as needed to enforce the invariants.

Allow for future delivery mechanisms such as the following.

- TmuxTransport
- SocketTransport
- FileTransport
- QueueTransport

Implement only `TmuxTransport` initially.

## 7. Delivery via tmux

Use tmux `send-keys -l` to enter message text.

- Resolve the destination from the agent ID.
- Require an exact session name match.
- Identify a unique destination pane.
- Send text and Enter separately.
- Use Go's `os/exec`.
- Never execute commands through a shell.
- Do not expose arbitrary tmux commands through MCP.
- Initially reject messages containing newlines, ESC, or other control characters.

When tmux injects input directly, the recipient may be busy, using a shell, or waiting for approval.

Make direct delivery an explicit experimental opt-in. Send only to destinations an administrator has confirmed are ready.

Document in the README that tmux alone cannot fully verify readiness. Do not assume direct delivery is safe for unattended operation.

Never retry failed sends automatically.

## 8. Invariants

Enforce all of the following.

1. Reject messages to unregistered agents.
2. Never deliver on a partial agent ID match.
3. Reject messages to the sender itself.
4. Reject empty messages.
5. Reject messages containing control characters.
6. Reject messages exceeding the configured maximum length.
7. Tool input cannot execute arbitrary shell or tmux commands.
8. Sending a message cannot start or stop agents or change registrations.
9. Prohibit direct sends to destinations whose readiness has not been confirmed.
10. Never report an error as success.

Startup arguments alone do not provide strong sender authentication. An administrator must protect the configuration and startup environment.

## 9. Logging

Record these fields for communication events.

- Message ID
- Sender
- Recipient
- Send timestamp
- Message length
- Result

Disable message body logging by default.

Keep ordinary logs off stdout to avoid disrupting MCP communication over stdio.

## 10. Proposed directory layout

```text
agent-mcp/
├── cmd/
│   └── agent-mcp/
│       └── main.go
├── internal/
│   ├── agent/
│   ├── config/
│   ├── message/
│   ├── transport/
│   │   └── tmux/
│   └── server/
├── configs/
│   └── example.json
├── tests/
│   └── integration/
├── go.mod
├── Makefile
├── README.md
└── LICENSE
```

Avoid excessive abstraction. Simplify the layout to suit the size of the implementation.

## 11. Tests

### Unit tests

- Successful agent registration
- Rejection of unregistered recipients
- Rejection of partial matches
- Rejection of messages to self
- Rejection of empty messages
- Message length validation
- Rejection of control characters
- Delivery error handling
- Rejection of unauthorized destinations
- Safe command arguments

### Integration tests

Test with real tmux.

Use a dedicated tmux server or socket to avoid affecting the user's existing sessions.

Verify delivery with a dummy receiver without launching Claude Code or Codex CLI.

## 12. Out of scope

Exclude the following from the initial implementation.

- Starting, stopping, or managing AI processes
- Task scheduling
- Managing autonomous discussions
- Message persistence
- Automatic replies
- Automatic retries
- Consensus among agents
- Web UI
- Distributed operation

In the future, consider adding a message queue and `receive_messages` so recipients can retrieve messages when ready.

## 13. Development steps

1. Review requirements and invariants.
2. Design the architecture and directory layout.
3. Separate Transport and MCP responsibilities.
4. Implement the minimum required features.
5. Write unit tests.
6. Write integration tests using tmux.
7. Run all tests.
8. Document MCP registration for Claude Code and Codex CLI in the README.

Resolve ambiguities or design conflicts before implementation. Do not add features unilaterally.

Never require users to disable agent sandboxes. Give the MCP server only the minimum permissions explicitly granted by an administrator.

The goal is a safety-conscious communication interface for existing AI agents. A full-featured agent framework is outside the scope of this work.

## Delivery locking and status lookup

On macOS and Linux, run cooperating processes under one OS user with a shared local `/tmp` and PID namespace. MCP and agentctl use flock on a directory per tmux server PID and pane ID under `/tmp/agent-mcp-locks-<UID>` (0700), independent of configuration and recording. Administrators must protect this tree from moves, removal and periodic cleanup during use. Replacing the keep file inside leaves the directory lock intact.

Lock acquisition waits up to three seconds. Failure prevents input. The lock covers destination validation, body input, delay, recheck and Enter. Different panes can proceed concurrently. The OS releases locks on exit, which proves nothing about submission. Human input, unrelated tools and receiver state changes remain possible. Never run unattended. Check readiness each time. There is no automatic clearing or resending of leftover text.

`status` tracks delivery. Validation rejection, cancellation before input and lock failure leave delivery unattempted. After a recorded request, use `not_attempted` (`message.not_attempted`) for no input attempt, `submitted` (`message.sent`) for successful Enter and `failed` (`message.failed`) for an interrupted attempt. Input may already be present after failure.

`recording_status` is `disabled` for recording off, `confirmed` for verified writes and `unconfirmed` otherwise. An unconfirmed `message.requested` prevents both delivery and result recording. A lone request after restart yields `unknown` / `unconfirmed` without inventing an event. Missing requests and query errors produce lookup errors. Recording failures preserve the known delivery status and ID in structured MCP responses and memory.

Use tmux -u with `PID|%pane_number|dead|in_mode|session_name`. Validate the first four fields and compare the entire remaining name exactly. Reject malformed listings before input.
