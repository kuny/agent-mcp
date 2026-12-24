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
	if err != nil || c.Max != 1000 || c.Agents["a"].Confirmed || c.Agents["a"].SubmitDelayMS != 0 {
		t.Fatal(c, err)
	}
	if _, err := Load(path, "b"); err == nil {
		t.Fatal("unknown sender")
	}
	for _, data := range []string{
		`{"agents":{"a":{"transport":"tmux","session":"one"},"human":{"transport":"tmux","session":"two"}}}`,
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

func TestSubmitDelay(t *testing.T) {
	path := t.TempDir() + "/config.json"
	for raw, want := range map[string]SubmitDelayMS{"0": 0, "500": 500, "10000": 10000, "-1": -1, "10001": -1, "null": -1, "1.5": -1, `"500"`: -1} {
		data := `{"agents":{"a":{"transport":"tmux","session":"one","submit_delay_ms":` + raw + `}}}`
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := Load(path, "a")
		if (err != nil) != (want < 0) || err == nil && c.Agents["a"].SubmitDelayMS != want {
			t.Errorf("delay %s: %v, %v", raw, c, err)
		}
	}
}
