package admin

import (
	"context"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/checkouttext"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// Translations are gated as the thing they word is: a delivery option under the checkout permissions, a shipping method under its zone's, a payment method under payments - each on the channel it belongs to

func (r *Resolver) deliveryOptionForText(ctx context.Context, optionID string, write bool) (uuid.UUID, error) {
	id, err := uuid.Parse(optionID)
	if err != nil {
		return uuid.Nil, errInvalidID("delivery_option", err)
	}
	if write {
		if _, err := r.requireOptionScope(ctx, id); err != nil {
			return uuid.Nil, err
		}
		return id, nil
	}
	if err := auth.RequirePermission(ctx, r.AdminSvc, "checkout.view"); err != nil {
		return uuid.Nil, err
	}
	o, err := r.DeliverySvc.GetOption(ctx, id)
	if err != nil {
		return uuid.Nil, err
	}
	if err := r.requireCheckout(ctx, o.ChannelID, false); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *Resolver) shippingMethodForText(ctx context.Context, methodID string, write bool) (uuid.UUID, error) {
	id, err := uuid.Parse(methodID)
	if err != nil {
		return uuid.Nil, errInvalidID("shipping_method", err)
	}
	slug := "settings.view"
	if write {
		slug = "settings.manage"
	}
	if _, err := r.requireMethodScope(ctx, id, slug); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *Resolver) paymentMethodForText(ctx context.Context, channelID, providerSlug string, write bool) (uuid.UUID, error) {
	slug := "payments.view"
	if write {
		slug = "payments.manage"
	}
	if err := auth.RequirePermission(ctx, r.AdminSvc, slug); err != nil {
		return uuid.Nil, err
	}
	chID, err := uuid.Parse(channelID)
	if err != nil {
		return uuid.Nil, errInvalidID("channel", err)
	}
	if err := auth.RequireChannelPermission(ctx, r.AdminSvc, slug, chID, nil); err != nil {
		return uuid.Nil, err
	}
	return r.CheckoutTextSvc.PaymentMethodID(ctx, chID, providerSlug)
}

func (r *Resolver) checkoutTexts(ctx context.Context, subject checkouttext.Subject, id uuid.UUID) ([]*model.CheckoutTextTranslation, error) {
	texts, err := r.CheckoutTextSvc.Translations(ctx, subject, id)
	if err != nil {
		return nil, err
	}
	return toCheckoutTextModels(texts), nil
}

func (r *Resolver) saveCheckoutTexts(ctx context.Context, subject checkouttext.Subject, id uuid.UUID, in []*model.CheckoutTextTranslationInput) ([]*model.CheckoutTextTranslation, error) {
	texts := make([]checkouttext.Text, 0, len(in))
	for _, t := range in {
		if t == nil {
			continue
		}
		text := checkouttext.Text{Locale: t.Locale, Name: t.Name}
		if t.Detail != nil {
			text.Detail = *t.Detail
		}
		texts = append(texts, text)
	}
	saved, err := r.CheckoutTextSvc.Save(ctx, subject, id, texts)
	if err != nil {
		return nil, err
	}
	return toCheckoutTextModels(saved), nil
}

func toCheckoutTextModels(texts []checkouttext.Text) []*model.CheckoutTextTranslation {
	out := make([]*model.CheckoutTextTranslation, 0, len(texts))
	for _, t := range texts {
		out = append(out, &model.CheckoutTextTranslation{Locale: t.Locale, Name: t.Name, Detail: t.Detail})
	}
	return out
}
