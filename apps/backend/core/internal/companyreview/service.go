package companyreview

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// ChannelLocales tells the service which languages a channel sells in, its default first
type ChannelLocales interface {
	ChannelLocales(ctx context.Context, channelID uuid.UUID) ([]string, error)
}

// LocaleValidator is the slim view of locale.Service a label write needs - nil accepts any locale code
type LocaleValidator interface {
	EnsureExists(ctx context.Context, code string) error
}

type Service struct {
	repo     *postgresRepository
	tx       *txrunner.Manager
	channels ChannelLocales
	buyers   Buyers
	// cfg optional - nil reads every channel as having company reviews off
	cfg *config.Service
	// bus optional - nil makes every write silent
	bus *events.Bus
	// locales optional - nil accepts any locale code on a label
	locales LocaleValidator
}

func NewService(repo *postgresRepository, txMgr *txrunner.Manager, channels ChannelLocales, buyers Buyers) *Service {
	return &Service{repo: repo, tx: txMgr, channels: channels, buyers: buyers}
}

// SetConfig gives the service the settings to read. Without it company reviews are off everywhere, as on a fresh install
func (s *Service) SetConfig(cfg *config.Service) { s.cfg = cfg }

// SetEventBus is optional - omitting it makes every write silent
func (s *Service) SetEventBus(b *events.Bus) { s.bus = b }

// SetLocaleValidator is optional - omitting it stores a label under whatever locale code it is given
func (s *Service) SetLocaleValidator(v LocaleValidator) { s.locales = v }

// Settings returns what the channel has decided about company reviews
func (s *Service) Settings(ctx context.Context, channelID uuid.UUID) Settings {
	return ReadSettings(ctx, s.cfg, channelID)
}

// DefaultLocale is the channel's default locale, lowercase - what an aspect is labelled in when the page's locale has
// no label. "" when the channel can't be read, which leaves the label to whatever the aspect has
func (s *Service) DefaultLocale(ctx context.Context, channelID uuid.UUID) string {
	locales, err := s.channels.ChannelLocales(ctx, channelID)
	if err != nil || len(locales) == 0 {
		return ""
	}
	return normalizeLocale(locales[0])
}

// --- Aspects ---

// Aspects returns everything a channel asks or once asked about, in form order, retired aspects included
func (s *Service) Aspects(ctx context.Context, channelID uuid.UUID) ([]Aspect, error) {
	return s.repo.ListAspects(ctx, channelID)
}

// ActiveAspects returns what the channel's form asks about now, in form order
func (s *Service) ActiveAspects(ctx context.Context, channelID uuid.UUID) ([]Aspect, error) {
	all, err := s.repo.ListAspects(ctx, channelID)
	if err != nil {
		return nil, err
	}
	active := all[:0]
	for _, a := range all {
		if a.Active() {
			active = append(active, a)
		}
	}
	return active, nil
}

// SaveAspects makes the channel's aspects exactly the set given, in the order given: a row with no ID is added, one
// with an ID is changed, and an aspect the set leaves out is deleted. All of it or none of it.
//
// It refuses a set with more than MaxActiveAspects active, an aspect with no label in the channel's default locale,
// an ID that isn't one of this channel's aspects, and leaving out an aspect a review has rated - that one is retired
// instead, which keeps the ratings and takes it off the form
func (s *Service) SaveAspects(ctx context.Context, channelID uuid.UUID, set []AspectInput) ([]Aspect, error) {
	locales, err := s.channels.ChannelLocales(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if len(locales) == 0 {
		return nil, apperr.Conflictf("company review aspects: channel %s has no default locale", channelID)
	}
	defaultLocale := normalizeLocale(locales[0])

	active := 0
	seen := map[uuid.UUID]bool{}
	clean := make([]AspectInput, 0, len(set))
	for _, in := range set {
		if in.ID != uuid.Nil {
			if seen[in.ID] {
				return nil, ErrUnknownAspect
			}
			seen[in.ID] = true
		}
		labels, err := s.cleanLabels(ctx, in.Labels)
		if err != nil {
			return nil, err
		}
		if labels[defaultLocale] == "" {
			return nil, ErrAspectLabelRequired
		}
		in.Labels = labels
		if !in.Retired {
			active++
		}
		clean = append(clean, in)
	}
	if active > MaxActiveAspects {
		return nil, ErrTooManyAspects
	}

	var saved []Aspect
	err = s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		repo := s.repo.WithTx(t)
		if err := repo.LockAspects(ctx, channelID); err != nil {
			return err
		}
		existing, err := repo.ListAspects(ctx, channelID)
		if err != nil {
			return err
		}
		known := make(map[uuid.UUID]Aspect, len(existing))
		for _, a := range existing {
			known[a.ID] = a
		}
		for _, a := range existing {
			if seen[a.ID] {
				continue
			}
			if a.RatingCount > 0 {
				return ErrAspectInUse
			}
			if err := repo.DeleteAspect(ctx, channelID, a.ID); err != nil {
				return err
			}
		}
		for i, in := range clean {
			id := in.ID
			if id == uuid.Nil {
				if id, err = repo.CreateAspect(ctx, channelID, in, i); err != nil {
					return err
				}
			} else {
				if _, ok := known[id]; !ok {
					return ErrUnknownAspect
				}
				if err := repo.UpdateAspect(ctx, channelID, in, i); err != nil {
					return err
				}
			}
			if err := repo.SetAspectLabels(ctx, id, in.Labels); err != nil {
				return err
			}
		}
		saved, err = repo.ListAspects(ctx, channelID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if s.bus != nil {
		s.bus.Publish(ctx, &AspectsChanged{ChannelID: channelID})
	}
	return saved, nil
}

// cleanLabels keys the labels by lowercase locale, drops the blank ones, and refuses one that is too long or written
// for a locale the install doesn't have. Two spellings of one locale are one label - the later one in code order wins,
// which is the same each time
func (s *Service) cleanLabels(ctx context.Context, labels map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(labels))
	for _, code := range sortedKeys(labels) {
		locale, label := normalizeLocale(code), strings.TrimSpace(labels[code])
		if locale == "" || label == "" {
			continue
		}
		if utf8.RuneCountInString(label) > MaxAspectLabelLen {
			return nil, ErrFieldTooLong
		}
		if s.locales != nil {
			if err := s.locales.EnsureExists(ctx, locale); err != nil {
				return nil, err
			}
		}
		out[locale] = label
	}
	return out, nil
}
