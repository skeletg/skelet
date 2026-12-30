// Package mailsend is the one path core sends mail on - it resolves who the mail is from, delivers it, and tells Signals it happened
package mailsend

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/email"
	"github.com/skeletg/skelet/apps/backend/core/lib/safego"
)

// Identifies a send for reporting - MessageKey names the template slot it rendered from
type Spec struct {
	// uuid.Nil addresses the platform rather than a shop, which is what staff mail wants
	ChannelID  uuid.UUID
	CustomerID *uuid.UUID
	To         string
	MessageKey string
	OrderID    *uuid.UUID
	// Set only where the caller already holds a resolved identity - account mail reaches here through a projection that has one
	From string
	// What to call the sender when the channel never configured a name
	FallbackName string
}

// Tells the analytics spine a mail went out - structural so a mail path never imports the suite's client
type Recorder interface {
	RecordSent(ctx context.Context, sendID uuid.UUID, spec Spec) error
}

// The report runs off the request, so a hung suite can't hold up the password reset that sent the mail
const (
	recordTimeout  = 3 * time.Second
	maxRecordsLive = 64
)

type Sender struct {
	mail email.Sender
	cfg  *config.Service
	rec  Recorder

	records sync.WaitGroup
	slots   chan struct{}
}

func New(mail email.Sender, cfg *config.Service) *Sender {
	return &Sender{mail: mail, cfg: cfg, slots: make(chan struct{}, maxRecordsLive)}
}

func (s *Sender) Wait() { s.records.Wait() }

// Without one the mail still goes out, it just never reaches engagement reporting
func (s *Sender) SetRecorder(r Recorder) { s.rec = r }

// Delivers first and reports after, so a send that never left doesn't count as one
func (s *Sender) Send(ctx context.Context, spec Spec, subject, htmlBody, textBody string) error {
	if err := s.mail.Send(ctx, email.Message{
		From: s.from(ctx, spec), To: spec.To, Subject: subject, HTMLBody: htmlBody, TextBody: textBody,
	}); err != nil {
		return err
	}
	if s.rec != nil {
		s.record(ctx, spec)
	}
	return nil
}

func (s *Sender) record(ctx context.Context, spec Spec) {
	select {
	case s.slots <- struct{}{}:
	default:
		slog.WarnContext(ctx, "mailsend: send not reported to the suite, too many reports already waiting", "message", spec.MessageKey, "recipient_domain", recipientDomain(spec.To), "waiting", maxRecordsLive)
		return
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	s.records.Go(func() {
		defer func() { <-s.slots }()
		defer cancel()
		defer safego.Recover(rctx, "mailsend: report of a send to the suite")
		if err := s.rec.RecordSent(rctx, uuid.New(), spec); err != nil {
			slog.ErrorContext(ctx, "mailsend: send not reported to the suite", "message", spec.MessageKey, "recipient_domain", recipientDomain(spec.To), "err", err)
		}
	})
}

// The channel's configured sender identity, or the platform's when the mail belongs to no shop
func (s *Sender) from(ctx context.Context, spec Spec) string {
	if spec.From != "" {
		return spec.From
	}
	scope := config.DefaultScope
	if spec.ChannelID != uuid.Nil {
		id := spec.ChannelID
		scope = config.Scope{Kind: config.ScopeChannel, ChannelID: &id}
	}
	var addr, name string
	if s.cfg != nil {
		addr = config.String(ctx, s.cfg, "general/contact/email_from_address", scope)
		n := config.String(ctx, s.cfg, "general/contact/email_from_name", scope)
		name = strings.TrimSpace(n)
	}
	if name == "" {
		name = spec.FallbackName
	}
	return email.FromHeader(name, addr)
}

// Logs carry where a mail went, never who - the full address is personal data with no business in a log line
func recipientDomain(to string) string {
	if _, domain, ok := strings.Cut(to, "@"); ok {
		return "*@" + domain
	}
	return "*"
}
