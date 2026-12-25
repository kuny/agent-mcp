# agent-mcp extension design for a human-operated messaging CLI (agentctl)

[日本語](spec3.ja.md)

## 1. Purpose

Add `agentctl`, a CLI that lets people send messages to AI agents from a terminal.

Build it as an extension of the existing agent-mcp project.

Reuse the existing configuration file, message validation, delivery logic, and invariants.

## 2. Architecture

```text
Human
  |
  | agentctl
  |
  v
Shared Communication Core
  ^
  |
  | agent-mcp
  |
AI Agent

Shared Communication Core
  |
  v
Transport
  |
  v
tmux
```

MCP and the CLI provide two interfaces to the same messaging functionality.

## 3. CLI specification

### 3.1 List agents

```sh
agentctl --config config.json list
```

Display all registered agents.

Example output

```text
ID          TRANSPORT    AVAILABLE
claude      tmux         yes
codex       tmux         yes
```

`AVAILABLE` has the same meaning as in the existing MCP tool `list_agents`.

It guarantees neither recipient readiness nor safe direct delivery.

### 3.2 Send to one agent

```sh
agentctl --config config.json send claude "Please draft a design proposal."
```

```sh
agentctl --config config.json send codex "Please review the design proposal."
```

Example output

```text
claude: submitted
message_id: 019...
```

`submitted` has the same meaning as in the existing MCP tool `send_message`.

### 3.3 Broadcast

```sh
agentctl --config config.json send --all "Please discuss the design approach together."
```

Send the same message to every registered agent.

Example output

```text
claude: submitted
codex:  submitted

Submitted: 2
Failed: 0
```

Deliver sequentially in ascending agent ID order.

Broadcasts are non-atomic. Delivery may succeed for only some destinations.

### 3.4 Help

```sh
agentctl --help
```

### 3.5 Configuration file

Use `--config` to specify the configuration file.

If omitted, use `config.json` in the current directory.

## 4. Configuration file

Reuse the existing agent-mcp configuration file as is.

```json
{
  "max_message_length": 1000,
  "agents": {
    "claude": {
      "transport": "tmux",
      "session": "claude",
      "direct_send_confirmed": true,
      "submit_delay_ms": 0
    },
    "codex": {
      "transport": "tmux",
      "session": "codex",
      "direct_send_confirmed": true,
      "submit_delay_ms": 500
    }
  }
}
```

Do not add a separate configuration file for `agentctl`.

Maintain compatibility with existing configuration files.

## 5. Sender identity

Use `human` as the sender ID for messages sent via `agentctl`.

Provide no option to specify a sender ID.

Reserve `human` for the logical sender of CLI messages and prohibit registering it as a destination.

Include the sender ID in logs.

This ID does not authenticate the operator as human. Rely on external controls such as OS permissions to restrict execution.

## 6. Design principles

### 6.1 Reuse shared logic

Reuse the following existing functionality.

- Configuration loading
- Agent registration management
- Destination resolution
- Message validation
- Send permission checks
- Message ID generation
- Logging
- The Transport interface
- TmuxTransport
- Delays configured by `submit_delay_ms`

If MCP tool handlers contain shared logic, refactor only as needed to make it accessible to both MCP and the CLI.

Do not call MCP handlers directly from the CLI.

### 6.2 Permission boundaries

`agentctl` exposes the existing messaging functionality through another interface. It must preserve all existing restrictions.

Keep all send requirements in force for human operators.

Never send to destinations where `direct_send_confirmed` is disabled.

During experiments, an administrator must check the recipient's input state before use.

## 7. Broadcast behavior

Apply these rules to broadcasts.

1. Target registered agents only.
2. Send in ascending agent ID order.
3. Validate the message and check send permissions for every destination before starting delivery.
4. Recheck existing delivery conditions immediately before each send.
5. Apply each agent's `submit_delay_ms`.
6. Stop immediately on the first send error.
7. Report successful, failed, and unattempted destinations separately.
8. Do not roll back messages already sent.
9. Never retry automatically.

Example output after a partial failure

```text
claude: submitted
codex:  failed message_id=… recording_status=disabled
other:  not_attempted

Submitted: 1
Failed: 1
Not attempted: 1
```

## 8. Invariants

Preserve the existing agent-mcp invariants and add the following.

- MCP and the CLI produce identical message validation results.
- MCP and the CLI use identical per-destination settings.
- The CLI cannot execute arbitrary tmux commands.
- A broadcast never sends twice to the same destination.
- CLI input cannot override the sender ID.
- Report broadcast success only if every send succeeds.

## 9. Exit status

Use the following UNIX CLI exit codes.

| Exit code | Meaning |
|---|---|
| 0 | All requested operations succeeded |
| 1 | Runtime error, partial delivery failure, or cancellation |
| 2 | Invalid arguments or usage |

Write successful results to stdout and errors and diagnostics to stderr.

## 10. Directory layout

Keep the existing layout and make the following additions.

```text
agent-mcp/
├── cmd/
│   ├── agent-mcp/
│   │   └── main.go
│   └── agentctl/
│       └── main.go
├── internal/
├── configs/
├── docs/
├── Makefile
├── README.md
└── go.mod
```

Add an appropriate internal package if needed to isolate CLI logic.

Review the current implementation and avoid unnecessary directories or abstractions.

## 11. Build

Update the Makefile to build both executables with the following command.

```sh
make build
```

Build outputs

```text
bin/agent-mcp
bin/agentctl
```

Preserve the existing build procedure and behavior of agent-mcp.

## 12. Tests

Add tests for the following cases.

- Listing agents
- Successful delivery to one agent
- Rejection of unregistered recipients
- Rejection of unauthorized recipients
- Rejection of empty messages
- Maximum message length validation
- Rejection of newlines and control characters
- Fixed sender ID of `human`
- Broadcast delivery order
- Prevention of duplicate broadcast deliveries
- Per-destination delays
- Zero deliveries when validation fails before a broadcast
- Results and exit status after partial failure
- Invalid command arguments

Verify that all existing MCP tool and TmuxTransport tests still pass.

## 13. Documentation

Document how to use `agentctl` in the README.

Include these examples.

```sh
bin/agentctl list
bin/agentctl send claude "Please draft a design proposal."
bin/agentctl send codex "Please review the design proposal."
bin/agentctl send --all "Please discuss this together."
```

Explain non-atomic broadcasts, the limits of readiness checks, and how send errors are handled.

## 14. Out of scope

Exclude the following features from this change.

- Starting and stopping agents
- Interactive REPL
- GUI
- Persistent message history
- Message queues
- Automatic retries
- Group management
- Broadcasting through an MCP tool
- New communication protocols

## 15. Acceptance criteria

- `agentctl` builds successfully.
- Individual sends and broadcasts work.
- Both interfaces can share the existing configuration file.
- Existing MCP functionality remains unaffected.
- All tests pass.
- The README documents usage and limitations.

Inspect the existing code before implementation and keep changes to the minimum necessary.

After completion, report changes, test results, design decisions, and remaining limitations.

With recording enabled, report each send ID and recording_status. Unconfirmed recording stops broadcast with exit code 1. Count submitted messages as successes even then. Count all destinations as unattempted on preflight rejection.
