package config

import (
	"os"
	"testing"
)

func TestLoad(t *testing.T) {
	path := t.TempDir() + "/config.json"
	write := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"agents":{"a":{"transport":"tmux","session":"one"}}}`)
	c, err := Load(path, "a")
	if err != nil || c.Max != 1000 || c.Agents["a"].Confirmed {
		t.Fatal(c, err)
	}
	if _, err := Load(path, "b"); err == nil {
		t.Fatal("unknown sender")
	}
	for _, data := range []string{
		`{"agents":{"a":{"transport":"tmux","session":"one"},"b":{"transport":"tmux","session":"one"}}}`,
		`{"agents":{"a":{"transport":"other","session":"one"}}}`,
		`{"max_message_length":0,"agents":{"a":{"transport":"tmux","session":"one"}}}`,
	} {
		write(data)
		if _, err := Load(path, "a"); err == nil {
			t.Fatal(data)
		}
	}
}
