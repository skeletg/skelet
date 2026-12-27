package checkouttext

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

type postgresRepository struct {
	q  *db.Queries
	tx *txrunner.Manager
}

func NewRepository(q *db.Queries, tx *txrunner.Manager) Repository {
	return &postgresRepository{q: q, tx: tx}
}

func (r *postgresRepository) List(ctx context.Context, subject Subject, ids []uuid.UUID) (map[uuid.UUID][]Text, error) {
	out := map[uuid.UUID][]Text{}
	if len(ids) == 0 {
		return out, nil
	}
	switch subject {
	case DeliveryOption:
		rows, err := r.q.ListDeliveryOptionTranslations(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.OptionID] = append(out[row.OptionID], Text{Locale: row.Locale, Name: row.Name, Detail: row.Description})
		}
	case ShippingMethod:
		rows, err := r.q.ListShippingMethodTranslations(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.MethodID] = append(out[row.MethodID], Text{Locale: row.Locale, Name: row.Name})
		}
	case PaymentMethod:
		rows, err := r.q.ListPaymentMethodTranslations(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.PaymentMethodID] = append(out[row.PaymentMethodID], Text{Locale: row.Locale, Name: row.DisplayName, Detail: row.Instructions})
		}
	default:
		return nil, ErrUnknownSubject
	}
	return out, nil
}

func (r *postgresRepository) Replace(ctx context.Context, subject Subject, id uuid.UUID, texts []Text) error {
	keep := make([]string, 0, len(texts))
	for _, t := range texts {
		keep = append(keep, t.Locale)
	}
	save := func(q *db.Queries) error {
		switch subject {
		case DeliveryOption:
			if err := q.DeleteDeliveryOptionTranslationsNotIn(ctx, db.DeleteDeliveryOptionTranslationsNotInParams{OptionID: id, Keep: keep}); err != nil {
				return err
			}
			for _, t := range texts {
				if _, err := q.UpsertDeliveryOptionTranslation(ctx, db.UpsertDeliveryOptionTranslationParams{OptionID: id, Locale: t.Locale, Name: t.Name, Description: t.Detail}); err != nil {
					return err
				}
			}
		case ShippingMethod:
			if err := q.DeleteShippingMethodTranslationsNotIn(ctx, db.DeleteShippingMethodTranslationsNotInParams{MethodID: id, Keep: keep}); err != nil {
				return err
			}
			for _, t := range texts {
				if _, err := q.UpsertShippingMethodTranslation(ctx, db.UpsertShippingMethodTranslationParams{MethodID: id, Locale: t.Locale, Name: t.Name}); err != nil {
					return err
				}
			}
		case PaymentMethod:
			if err := q.DeletePaymentMethodTranslationsNotIn(ctx, db.DeletePaymentMethodTranslationsNotInParams{PaymentMethodID: id, Keep: keep}); err != nil {
				return err
			}
			for _, t := range texts {
				if _, err := q.UpsertPaymentMethodTranslation(ctx, db.UpsertPaymentMethodTranslationParams{PaymentMethodID: id, Locale: t.Locale, DisplayName: t.Name, Instructions: t.Detail}); err != nil {
					return err
				}
			}
		default:
			return ErrUnknownSubject
		}
		return nil
	}
	if r.tx == nil {
		return save(r.q)
	}
	return r.tx.InTransaction(ctx, func(t *sql.Tx) error { return save(r.q.WithTx(t)) })
}

func (r *postgresRepository) PaymentMethodID(ctx context.Context, channelID uuid.UUID, providerSlug string) (uuid.UUID, error) {
	id, err := r.q.GetPaymentMethodID(ctx, db.GetPaymentMethodIDParams{ChannelID: channelID, ProviderSlug: providerSlug})
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrPaymentMethodNotSetUp
	}
	return id, err
}
