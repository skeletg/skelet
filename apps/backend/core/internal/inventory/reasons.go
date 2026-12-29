package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/slug"
)

// Why a location's quantity was changed by hand, from the merchant's own list - not the ledger's Reason, which stays
// manual_adjustment for those rows. Code is what an integration sends and receives and never changes; Name is what an admin reads
type AdjustmentReason struct {
	ID        uuid.UUID
	Code      string
	Name      string
	IsActive  bool
	SortOrder int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

type CreateAdjustmentReasonInput struct {
	Code      string
	Name      string
	IsActive  bool
	SortOrder int32
}

// Nil leaves a field as it is - there is no Code, which is fixed at creation
type UpdateAdjustmentReasonInput struct {
	ID        uuid.UUID
	Name      *string
	IsActive  *bool
	SortOrder *int32
}

var (
	ErrReasonNotFound     = errors.New("adjustment reason not found")
	ErrReasonInvalidCode  = errors.New("adjustment reason code must be lowercase letters, digits, hyphens or underscores")
	ErrReasonNameRequired = errors.New("adjustment reason name is required")
	ErrReasonCodeTaken    = errors.New("adjustment reason code already in use")
	ErrReasonInUse        = errors.New("adjustment reason is used by stock changes - deactivate it instead")
	ErrReasonUnknown      = errors.New("unknown or inactive adjustment reason")
)

// Inactive ones are left out unless asked for - a picker wants the active list, the page that manages them wants all
func (s *Service) ListAdjustmentReasons(ctx context.Context, includeInactive bool) ([]AdjustmentReason, error) {
	return s.repo.ListAdjustmentReasons(ctx, includeInactive)
}

func (s *Service) GetAdjustmentReason(ctx context.Context, id uuid.UUID) (AdjustmentReason, error) {
	return s.repo.GetAdjustmentReasonByID(ctx, id)
}

func (s *Service) CreateAdjustmentReason(ctx context.Context, input CreateAdjustmentReasonInput) (AdjustmentReason, error) {
	if err := slug.ValidateIdentifier(input.Code, ErrReasonInvalidCode); err != nil {
		return AdjustmentReason{}, err
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return AdjustmentReason{}, ErrReasonNameRequired
	}
	return s.repo.CreateAdjustmentReason(ctx, input)
}

func (s *Service) UpdateAdjustmentReason(ctx context.Context, input UpdateAdjustmentReasonInput) (AdjustmentReason, error) {
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return AdjustmentReason{}, ErrReasonNameRequired
		}
		input.Name = &name
	}
	return s.repo.UpdateAdjustmentReason(ctx, input)
}

// Refused with ErrReasonInUse once any stock change names the reason - the foreign keys that point here are the one
// statement of "in use", so a new place that stores a reason is covered the day its column exists
func (s *Service) DeleteAdjustmentReason(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteAdjustmentReason(ctx, id)
}

// The active reason a caller named by code - nil when it named none, ErrReasonUnknown for a code that is missing or
// switched off, so a typo can't quietly file a stock change under nothing
func (s *Service) resolveReason(ctx context.Context, code string) (*AdjustmentReason, error) {
	if code == "" {
		return nil, nil
	}
	reason, err := s.repo.GetAdjustmentReasonByCode(ctx, code)
	if errors.Is(err, ErrReasonNotFound) || (err == nil && !reason.IsActive) {
		return nil, fmt.Errorf("%w: %q", ErrReasonUnknown, code)
	}
	if err != nil {
		return nil, err
	}
	return &reason, nil
}
