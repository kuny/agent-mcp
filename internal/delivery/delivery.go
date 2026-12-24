package delivery

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"agent-mcp/internal/config"
)

type Transport interface {
	Available(context.Context, string) (bool, error)
	Send(context.Context, string, string) error
}

type Service struct {
	cfg       config.Config
	sender    string
	transport Transport
}

type Entry struct {
	ID        string `json:"id"`
	Available bool   `json:"available"`
}

type Receipt struct {
	ID     string `json:"message_id"`
	Status string `json:"status"`
}

func New(cfg config.Config, sender string, t Transport) Service {
	return Service{cfg, sender, t}
}

func (s Service) IDs() []string { return slices.Sorted(maps.Keys(s.cfg.Agents)) }

func (s Service) List(ctx context.Context) ([]Entry, error) {
	var out []Entry
	for _, id := range s.IDs() {
		ok, err := s.transport.Available(ctx, s.cfg.Agents[id].Session)
		if err != nil {
			return nil, err
		}
		out = append(out, Entry{id, ok})
	}
	return out, nil
}

func (s Service) Validate(recipient, message string) error {
	a, ok := s.cfg.Agents[recipient]
	switch {
	case !ok:
		return errors.New("unknown recipient")
	case recipient == s.sender:
		return errors.New("cannot send to self")
	case !a.Confirmed:
		return errors.New("direct delivery not confirmed")
	case strings.Contains(strings.ToLower(message), "[agent-mcp"):
		return errors.New("reserved agent-mcp tag in message")
	case strings.TrimSpace(message) == "":
		return errors.New("empty message")
	case utf8.RuneCountInString(message) > s.cfg.Max:
		return errors.New("message too long")
	case strings.IndexFunc(message, unicode.IsControl) >= 0 || strings.ContainsAny(message, "\u2028\u2029"):
		return errors.New("control characters or line breaks prohibited")
	}

	return nil
}

func (s Service) Send(ctx context.Context, recipient, message string) (Receipt, error) {
	return s.SendReply(ctx, recipient, message, "")
}

// rand.Text uses unpadded base32 and may grow in future Go versions.
var messageID = regexp.MustCompile(`^[A-Z2-7]{26,128}$`)

func (s Service) SendReply(ctx context.Context, recipient, message, replyTo string) (Receipt, error) {
	id := rand.Text()
	n := utf8.RuneCountInString(message)
	status := "rejected"
	defer func() {
		slog.Info("send_message", "message_id", id, "sender", s.sender, "recipient", recipient, "length", n, "result", status)
	}()

	if err := s.Validate(recipient, message); err != nil {
		return Receipt{}, err
	}
	if replyTo != "" && !messageID.MatchString(replyTo) {
		return Receipt{}, errors.New("invalid reply_to")
	}
	if s.sender != config.Human {
		tag := "[agent-mcp from=" + url.QueryEscape(s.sender) + " id=" + id
		if replyTo != "" {
			tag += " re=" + replyTo
		}
		message = tag + "] " + message
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	status = "failed"
	if err := s.transport.Send(ctx, s.cfg.Agents[recipient].Session, message); err != nil {
		return Receipt{id, status}, err
	}
	status = "submitted"
	return Receipt{id, status}, nil
}
