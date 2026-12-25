package delivery

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"agent-mcp/internal/config"
	"agent-mcp/internal/eventstore"
)

type beforeInput struct{ error }

func (e beforeInput) Unwrap() error { return e.error }

// BeforeInput marks transport failures before the first input attempt.
func BeforeInput(err error) error { return beforeInput{err} }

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
	RecordingStatus string `json:"recording_status"`
	ID              string `json:"message_id"`
	Status          string `json:"status"`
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
	r := Receipt{ID: id, Status: "not_attempted", RecordingStatus: "disabled"}
	if s.cfg.EventStore.Enabled {
		r.RecordingStatus = "unconfirmed"
	}
	defer func() {
		slog.Info("send_message", "message_id", id, "sender", s.sender, "recipient", recipient, "length", n, "delivery_status", r.Status, "recording_status", r.RecordingStatus)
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
		return r, err
	}
	a := s.cfg.Agents[recipient]
	store := s.cfg.EventStore
	data := eventstore.Data{Project: store.Project, Sender: s.sender, MessageID: id, Recipient: recipient, Transport: a.Transport}
	if store.Enabled {
		if err := eventstore.Append(ctx, store, "message.requested", data); err != nil {
			return r, fmt.Errorf("request recording unconfirmed: %w", err)
		}
	}
	kind := "message.not_attempted"
	err := ctx.Err()
	if err == nil {
		err = s.transport.Send(ctx, a.Session, message)
		var before beforeInput
		if err == nil {
			r.Status, kind = "submitted", "message.sent"
		} else if !errors.As(err, &before) {
			r.Status, kind = "failed", "message.failed"
		}
	}
	if store.Enabled {
		// Cancellation can interrupt delivery. Still give its result a bounded write.
		if recordErr := eventstore.Append(context.WithoutCancel(ctx), store, kind, data); recordErr != nil {
			err = errors.Join(err, fmt.Errorf("result recording unconfirmed; do not retry automatically: %w", recordErr))
		} else {
			r.RecordingStatus = "confirmed"
		}
	}
	return r, err
}

func (s Service) StoredReceipt(ctx context.Context, id string) (Receipt, error) {
	if s.cfg.EventStore.Enabled && messageID.MatchString(id) {
		status, err := eventstore.Lookup(ctx, s.cfg.EventStore, s.sender, id)
		if err != nil {
			return Receipt{}, fmt.Errorf("delivery status unknown: %w", err)
		}
		if status != "" {
			recording := "confirmed"
			if status == "unknown" {
				recording = "unconfirmed"
			}
			return Receipt{ID: id, Status: status, RecordingStatus: recording}, nil
		}
	}
	return Receipt{}, errors.New("unknown or expired message_id")
}
