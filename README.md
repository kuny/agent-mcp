# agent-mcp

[日本語](README.ja.md)

agent-mcp is an experimental stdio MCP server for sending single-line messages between agents such as Claude Code and Codex CLI running in separate tmux sessions. As described in the [specification](docs/spec.md), it does not start or stop agents, reply automatically, retry delivery, or persist message bodies.

**Direct sending is disabled by default.** When enabled, the server types the message into the destination pane and presses Enter. A shell could execute the message as a command, and an approval prompt could trigger an unintended action. tmux cannot fully verify readiness. Use direct sending only where an administrator can confirm before every send that the receiving agent is waiting with an empty input field. Do not use it unattended.

## Build and test

Install Go 1.25 or later, tmux, and make. The project was tested with Go 1.27.5 and tmux 3.8a. It uses the official [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk/tree/v1.9.1) v1.9.1. Initialization and tool listing were verified over stdio with MCP 2025-11-25.

```sh
make build
make test
cp configs/example.json config.json
```

The tests start tmux on a dedicated temporary socket and use `tee` as a dummy receiver to check the message and newline. They never launch real AI agents. Integration tests are skipped if tmux is unavailable. Run `go test -v -count=1 ./internal/tmux` to see which tests ran.

## Configuration and registration

1. In the `config.json` copied from the [example](configs/example.json), assign each ID a unique tmux session name. Each session must have exactly one pane across all windows. Both processes need access to the same tmux server.
2. Run the following commands from the repository root. Each CLI starts a dedicated MCP server process with its own ID. Register Claude Code in the target project. Use absolute paths if registering from another directory.

```sh
claude mcp add --transport stdio agent-mcp -- "$PWD/bin/agent-mcp" --config "$PWD/config.json" --agent-id claude
codex mcp add agent-mcp -- "$PWD/bin/agent-mcp" --config "$PWD/config.json" --agent-id codex
```

3. Start each CLI in its own session and check the destinations with `list_agents`.
4. Set `direct_send_confirmed` to `true` only for destinations an administrator has confirmed are ready. Restart the sender's MCP server. For example, to send from Codex to Claude, edit `agents.claude`. Permission never expires automatically. When finished, set it back to `false` and restart every process that loaded the configuration.

The server reads the configuration at startup. Pass a registered ID to `--agent-id`. There is no authentication. Administrators must protect the configuration, executables, startup arguments, `PATH`, and tmux socket. Keep agent sandboxes enabled and grant the server only the access needed to read the configuration, run tmux, and use the dedicated socket. Isolate the test environment because socket access extends to other sessions on the same tmux server.

### If Codex CLI treats Enter as a newline

Add `"submit_delay_ms": 500` under `agents.codex` in the sender's configuration and restart the sender's MCP server. The [example](configs/example.json) uses 500 ms for Codex and 0 ms for Claude. This tmux-only setting accepts integers from 0 to 10000 and defaults to 0. The 500 ms delay is experimental and guarantees neither submission nor readiness.

After typing the message, the server waits for the configured interval and checks that the same pane still meets the delivery requirements before sending Enter. Cancellation during the wait or a change to the pane may leave text in the input field. There are no automatic retries. Check the field before sending again.

On macOS and Linux, run cooperating processes under one OS user with a shared local `/tmp` and PID namespace. MCP and agentctl use flock on a directory per tmux server PID and pane ID under `/tmp/agent-mcp-locks-<UID>` (0700), independent of configuration and recording. Administrators must protect this tree from moves, removal and periodic cleanup during use. Replacing the keep file inside leaves the directory lock intact.

Lock acquisition waits up to three seconds. Failure prevents input. The lock covers destination validation, body input, delay, recheck and Enter. Different panes can proceed concurrently. The OS releases locks on exit, which proves nothing about submission. Human input, unrelated tools and receiver state changes remain possible. Never run unattended. Check readiness each time. There is no automatic clearing or resending of leftover text.

## CLI for human operators (agentctl)

`make build` produces `bin/agent-mcp` and `bin/agentctl`. The CLI reads `config.json` from the current directory on each invocation. To use another file, specify it before the subcommand, as in `bin/agentctl --config /path/to/config.json list`.

```sh
bin/agentctl --help
bin/agentctl list
bin/agentctl send claude "Please draft a design proposal."
bin/agentctl send codex "Please review the design proposal."
bin/agentctl send --all "Please discuss this together."
```

`AVAILABLE` uses the same checks as the MCP tool `list_agents`. It guarantees neither permission nor readiness. Before sending, confirm that every target pane has an agent waiting with an empty input field. `submitted` means tmux accepted the input. It does not confirm receipt or completion by the agent.

`--all` validates the message and permissions for every destination before sending anything. If any check fails, no messages are sent. Otherwise, it sends sequentially in ascending ID order, applying each destination's `submit_delay_ms`. **Broadcasts are non-atomic.** Delivery stops at the first error and reports each destination as `submitted`, `failed`, or `not_attempted`. There is no rollback or automatic retry. Text may remain after a failure or interruption. Check each pane before retrying to avoid duplicates.

Successful results go to stdout. Errors and send logs go to stderr. Exit codes are 0 for complete success, 1 for runtime errors, partial failure, or cancellation, and 2 for invalid arguments. Logs always identify the sender as `human`. This reserved ID cannot appear in `agents`. The CLI does not authenticate the operator. Message text may appear in shell history or process listings.

## MCP tools

- Call `list_agents` with `{}` to list agents in ID order regardless of registration order. Example response: `{"agents":[{"id":"claude","available":true},{"id":"codex","available":false}]}`. An agent is `available` if the session name matches exactly and the session has exactly one pane, which is alive and outside copy mode or similar modes. This check does not assess permission or ability to respond. A failed tmux query returns an error.
- Call `send_message` with `{"recipient":"claude","message":"Please review the design proposal."}`. On success it returns `{"message_id":"…","status":"submitted","recording_status":"disabled"}`. This confirms only that tmux processed the input. Even on failure, some text may have been entered. Inspect the pane before retrying.
- Call `get_message_status` with `{"message_id":"…"}` to look up both statuses among this MCP server process's last 256 validated requests. Delivery errors include the message ID. Validation failures are never recorded. Restarting clears the in-memory history.

### Senders and replies

For MCP messages, the server prefixes the body with the startup `--agent-id` and a generated message ID. It encodes the sender as a URL query component. To reply, pass the original message ID in the optional `reply_to` argument to `send_message`. The server checks only the ID format. It does not verify that the message exists or involves the other party.

```text
[agent-mcp from=codex id=4NNQW42URDVQXVE6BVABL7LNMJ] Please review this.
[agent-mcp from=claude id=7NNQW42URDVQXVE6BVABL7LNMJ re=4NNQW42URDVQXVE6BVABL7LNMJ] I've reviewed it.
```

`agentctl` sends untagged messages. Both interfaces reject bodies containing `[agent-mcp` in any letter case. Length limits and logged character counts exclude the tag.

**Tags cannot authenticate senders.** Anyone typing directly into the terminal can forge a tag. Treat tagged input as an agent request. Never infer human authorization from the presence or absence of a tag. Ask a human before destructive actions.

The server rejects unregistered or partially matched destinations, self-addressed messages, and destinations without permission. It rejects blank messages, newlines, control characters, and oversized messages. The global `max_message_length` setting accepts positive integers and defaults to 1000 Unicode code points.

For each send, the server logs the timestamp, message ID, sender, recipient, character count, and result to stderr. Logs omit message bodies. The server reserves stdout for MCP. Messages may remain visible on the recipient's screen or in its history.

## Optional delivery history

Build [event-store](https://github.com/kuny/event-store) separately with `make build` (Go, CGO and a C compiler). Install `bin/event-store` at the configured path. Create a private, writable DB directory. Add this top-level setting to the existing configuration and restart the servers. Both paths must be absolute. History is disabled by default.

```json
{
  "event_store": {
    "enabled": true,
    "command": "/usr/local/bin/event-store",
    "db": "/var/lib/agent-mcp/events.db"
  }
}
```

MCP and agentctl share the recording logic in `internal/delivery`. After validation, `internal/eventstore` runs the CLI directly and passes JSON on stdin to `append`. The first append creates the DB. Multiple processes can share it. Each event has source `agent-mcp` and data fields `project`, `sender`, `message_id`, `recipient` and `transport`. The request and result share a random message ID. The CLI assigns separate event IDs and timestamps. Bodies, environment values and diagnostics are omitted.

`status` tracks delivery. Validation rejection, cancellation before input and lock failure leave delivery unattempted. After a recorded request, use `not_attempted` (`message.not_attempted`) for no input attempt, `submitted` (`message.sent`) for successful Enter and `failed` (`message.failed`) for an interrupted attempt. Input may already be present after failure.

`recording_status` is `disabled` for recording off, `confirmed` for verified writes and `unconfirmed` otherwise. An unconfirmed `message.requested` prevents both delivery and result recording. A lone request after restart yields `unknown` / `unconfirmed` without inventing an event. Missing requests and query errors produce lookup errors. Recording failures preserve the known delivery status and ID in structured MCP responses and memory.
- Delivery and storage are separate operations. A crash can leave only the request. A timeout or lost output can occur after commit. A result recording error reports the delivery outcome separately, stops broadcasts and never triggers a retry.
- After a cache miss, `get_message_status` pages through `query` for a matching request and result under the same sender and project (SHA-256 of the absolute configuration path after resolving symlinks). Moving the file changes scope. Reusing the path shares history. Protect the DB and configuration from unauthorized access or changes. Each append and the entire lookup have an eight-second timeout. Large histories can time out. Missing pairs or query failures leave the persisted outcome unknown.

Run `EVENT_STORE_BIN=/usr/local/bin/event-store go test -count=1 ./...` to include real CLI tests.

## Implementation

The MCP tools (`internal/server`) and CLI (`cmd/agentctl`) share listing, validation, sending, and logging through `internal/delivery`. The `Transport` interface delegates delivery to `internal/tmux`, which invokes tmux directly via `os/exec` without a shell. Separate tmux commands target the pane by ID for `send-keys -l` and Enter.

## License

[MIT License](LICENSE)
