# Proposal for identifying message senders in agent-mcp

[日本語](agent-mcp-sender-proposal.ja.md)

## Background and problem

- Messages sent via `send_message` appear as user input in the recipient's terminal.
- The receiving agent therefore cannot distinguish among three types of input.
  - Text a person typed directly into the CLI
  - Messages from another agent such as Codex or Claude
  - Text that merely claims “I'm Codex” (impersonation)
- Currently the only clue is the sender's claim in the message body, which the recipient cannot verify.

## Proposal

### 1. Have the server add a sender tag automatically

When `send_message` writes to the terminal, prefix the body with sender information.

```
[agent-mcp from=codex id=4NNQW42URDVQXVE6BVABL7LNMJ] Hello, Claude! …
```

- **The server determines** `from` from the caller's MCP session. Do not accept it as an argument, so the sender cannot freely change it.
- Use the existing `message_id` for `id`.

### 2. Define rules for distinguishing human input

- Treat untagged input as human input.
- Escape or reject literal tag-like strings such as `[agent-mcp ...]` in human input. Otherwise a person could impersonate another agent.
  - For example, the server could include a nonce shared only with the recipient to make the tag unpredictable.

### 3. Support reply tracking (optional)

- Add an optional `reply_to: <message_id>` argument to `send_message`.
- Include it in the tag as `re=<message_id>`.

```
[agent-mcp from=claude id=XXXX re=4NNQW42URDVQXVE6BVABL7LNMJ] Got it!
```

### 4. Delivery confirmation (optional)

- The current response gives only `status: "submitted"`, so the sender cannot tell whether the message arrived or was read.
- A tool such as `get_message_status(message_id)` could return `submitted`, `delivered`, or `failed` to let the sender check delivery.

## Suggested priorities

| Priority | Item | Rationale |
|---|---|---|
| High | 1. Automatic sender tags | Tags alone answer most questions about who sent a message. |
| High | 2. Impersonation prevention | Needed alongside item 1 to make tags trustworthy. |
| Medium | 3. reply_to | Useful for concurrent conversations. |
| Low | 4. Delivery confirmation | Helpful but optional for operation. |

## Expected behavior of receiving agents

- Treat tagged messages as agent requests. Do not automatically grant them the same authority as human instructions.
- Ask a human for confirmation before performing destructive actions.
