package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"unicode"
)

type SubmitDelayMS int

func (d *SubmitDelayMS) UnmarshalJSON(data []byte) error {
	var value *int
	if err := json.Unmarshal(data, &value); err != nil || value == nil || *value < 0 || *value > 10000 {
		return errors.New("submit_delay_ms must be an integer between 0 and 10000")
	}
	*d = SubmitDelayMS(*value)
	return nil
}

type Agent struct {
	SubmitDelayMS SubmitDelayMS `json:"submit_delay_ms"`
	Transport     string        `json:"transport"`
	Session       string        `json:"session"`
	Confirmed     bool          `json:"direct_send_confirmed"`
}
type Config struct {
	Agents map[string]Agent `json:"agents"`
	Max    int              `json:"max_message_length"`
}

const Human = "human"

func Load(path, sender string) (Config, error) {
	c, err := LoadConfig(path)
	if err != nil {
		return Config{}, err
	}
	if _, ok := c.Agents[sender]; !ok {
		return Config{}, errors.New("unregistered sender")
	}
	return c, nil
}

func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	c := Config{Max: 1000}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Config{}, err
	}
	if dec.Decode(new(any)) != io.EOF || c.Max <= 0 {
		return Config{}, errors.New("invalid config or message limit")
	}
	if _, ok := c.Agents[Human]; ok {
		return Config{}, errors.New("human is a reserved ID")
	}
	seen := map[string]bool{}
	for id, a := range c.Agents {
		if strings.TrimSpace(id) == "" || strings.IndexFunc(id, unicode.IsControl) >= 0 || a.Transport != "tmux" || strings.TrimSpace(a.Session) == "" || strings.IndexFunc(a.Session, unicode.IsControl) >= 0 || seen[a.Session] {
			return Config{}, errors.New("invalid agent or duplicate session")
		}
		seen[a.Session] = true
	}
	return c, nil
}
