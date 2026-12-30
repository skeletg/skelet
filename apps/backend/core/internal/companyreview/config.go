package companyreview

import (
	"context"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

// Three knobs in the reviews section, set per channel: a channel without its own value takes the store-wide one. Off
// by default, so an install that never opens the page collects nothing
const (
	PathEnabled         = "reviews/company/enabled"
	PathSubject         = "reviews/company/subject"
	PathRequirePurchase = "reviews/company/require_purchase"
)

func init() {
	config.RegisterGroup(config.Group{
		Section:   "reviews",
		Slug:      "company",
		Label:     "Company Reviews",
		SortOrder: 3,
		// Said here and not left to the section, which internal/review registers
		Scoping: config.ScopingChannel,
	})
	config.Register(config.Definition{
		Path:        PathEnabled,
		Type:        config.TypeBool,
		Default:     "false",
		Label:       "Collect company reviews",
		Description: "Buyers can rate the company itself, and the storefront shows the approved ratings. Off, nothing is asked or shown; reviews already written are kept.",
	})
	config.Register(config.Definition{
		Path:    PathSubject,
		Type:    config.TypeSelect,
		Default: string(SubjectOrder),
		Options: []config.Option{
			{Value: string(SubjectOrder), Label: "Each order"},
			{Value: string(SubjectCompany), Label: "The company, once"},
		},
		Label: "What a buyer reviews",
		// The registry stores any string under a select; a subject the code doesn't know would read as the default
		Check: func(v string) error {
			if !Subject(v).Valid() {
				return apperr.Invalid("choose each order or the company")
			}
			return nil
		},
		Description: "Each order: one review per fulfilled order. The company, once: one review per customer. Changing it keeps the reviews written so far, which can no longer be edited by their authors.",
	})
	config.Register(config.Definition{
		Path:        PathRequirePurchase,
		Type:        config.TypeBool,
		Default:     "true",
		Label:       "Require a purchase",
		Description: "When buyers review the company once: only a customer with a fulfilled order can write one. A review of an order always needs its order.",
	})
}

// Settings is what a channel has decided about company reviews
type Settings struct {
	Enabled         bool
	Subject         Subject
	RequirePurchase bool
}

// What applies when nothing is stored, and when a value can't be read: nothing is collected
var defaultSettings = Settings{Enabled: false, Subject: SubjectOrder, RequirePurchase: true}

// ReadSettings reads a channel's settings, each falling back to the store-wide value and then to its default. A nil
// cfg (tests, the CLI) reads as the defaults
func ReadSettings(ctx context.Context, cfg *config.Service, channelID uuid.UUID) Settings {
	out := defaultSettings
	if cfg == nil {
		return out
	}
	scope := config.Scope{Kind: config.ScopeChannel, ChannelID: &channelID}
	if v, err := cfg.GetBool(ctx, PathEnabled, scope); err == nil {
		out.Enabled = v
	}
	if v, err := cfg.GetString(ctx, PathSubject, scope); err == nil && Subject(v).Valid() {
		out.Subject = Subject(v)
	}
	if v, err := cfg.GetBool(ctx, PathRequirePurchase, scope); err == nil {
		out.RequirePurchase = v
	}
	return out
}
