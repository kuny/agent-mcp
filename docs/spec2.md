# agent-mcp fix for the delay between text entry and submission

[日本語](spec2.ja.md)

## 1. Problem

When Claude Code sends a message to Codex CLI, the text appears correctly in the input field, but Codex sometimes interprets Enter as a newline instead of submitting the message.

The message stays in the input field and Codex never starts processing it.

Codex CLI's Paste Burst Detection may treat Enter immediately after text entry as part of the pasted content.

## 2. Proposed fix

Introduce a configurable delay in `TmuxTransport` between these operations.

1. Enter the message body with `tmux send-keys -l`.
2. Submit the message with `tmux send-keys Enter`.

The following illustrates the intended sequence.

```sh
tmux send-keys -t "$pane" -l -- "$message"
sleep 0.5
tmux send-keys -t "$pane" Enter
```

Follow the existing implementation approach. Use Go and avoid shell scripts.

## 3. New configuration setting

Add `submit_delay_ms` to each agent's configuration.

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

### Configuration rules

- Measure the delay in milliseconds.
- Default to 0 when omitted.
- Accept only nonnegative integers.
- Cap the value at 10000 to prevent excessive waits.
- Preserve compatibility with existing configuration files.
- Do not hard-code behavior based on the names Codex or Claude.
- Keep this setting specific to `TmuxTransport`.

A delay of 500 ms is an experimental starting point. It does not guarantee submission in Codex.

## 4. Implementation requirements

- Support context cancellation during the wait.
- Skip Enter if text entry fails.
- Skip Enter if cancellation occurs during the wait.
- After waiting, target the same pane that received the text.
- Before sending Enter, recheck pane existence and existing delivery conditions as far as possible.
- Skip Enter if the destination changed or disappeared.
- Never retry automatically or send extra Enter keystrokes.
- Do not assume the delay guarantees recipient readiness.

Account for the possibility that a failure leaves text in the recipient's input field.

## 5. Interface compatibility

Keep the input and output contracts of these MCP tools unchanged.

- `list_agents`
- `send_message`

Preserve existing invariants, send permissions, message length limits, and rejection of newlines and control characters.

Limit the change to delivery in `TmuxTransport`. Keep the communication protocol unchanged.

## 6. Tests

Add tests for the following behavior.

- Omitting the setting defaults to 0.
- A delay of 0 is valid.
- A delay of 500 is valid.
- Negative values and values above the limit are rejected.
- The configured delay occurs between entering text and sending Enter.
- A text entry failure prevents Enter.
- Context cancellation during the wait prevents Enter.
- A disappearing destination pane prevents Enter.
- Existing configuration files and tests continue to work.

Avoid relying on real elapsed time in unit tests wherever possible.

## 7. Documentation

Update the README and sample configuration file.

Include a `submit_delay_ms` example for cases where Codex CLI interprets Enter as a newline.

## 8. Scope

Limit this work to delay configuration and the delivery fix.

Do not add MCP tools, protocols, message queues, or automatic retries.

After the fix, run all tests and report the changes, verification results, and remaining limitations.
