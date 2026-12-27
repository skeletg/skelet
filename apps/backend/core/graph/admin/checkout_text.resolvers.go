package admin

import (
	"context"
	"errors"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/checkouttext"
)

func (r *mutationResolver) SaveDeliveryOptionTranslations(ctx context.Context, optionID string, translations []*model.CheckoutTextTranslationInput) ([]*model.CheckoutTextTranslation, error) {
	id, err := r.deliveryOptionForText(ctx, optionID, true)
	if err != nil {
		return nil, err
	}
	return r.saveCheckoutTexts(ctx, checkouttext.DeliveryOption, id, translations)
}

func (r *mutationResolver) SaveShippingMethodTranslations(ctx context.Context, methodID string, translations []*model.CheckoutTextTranslationInput) ([]*model.CheckoutTextTranslation, error) {
	id, err := r.shippingMethodForText(ctx, methodID, true)
	if err != nil {
		return nil, err
	}
	return r.saveCheckoutTexts(ctx, checkouttext.ShippingMethod, id, translations)
}

func (r *mutationResolver) SavePaymentMethodTranslations(ctx context.Context, channelID string, providerSlug string, translations []*model.CheckoutTextTranslationInput) ([]*model.CheckoutTextTranslation, error) {
	id, err := r.paymentMethodForText(ctx, channelID, providerSlug, true)
	if err != nil {
		return nil, err
	}
	return r.saveCheckoutTexts(ctx, checkouttext.PaymentMethod, id, translations)
}

func (r *queryResolver) DeliveryOptionTranslations(ctx context.Context, optionID string) ([]*model.CheckoutTextTranslation, error) {
	id, err := r.deliveryOptionForText(ctx, optionID, false)
	if err != nil {
		return nil, err
	}
	return r.checkoutTexts(ctx, checkouttext.DeliveryOption, id)
}

func (r *queryResolver) ShippingMethodTranslations(ctx context.Context, methodID string) ([]*model.CheckoutTextTranslation, error) {
	id, err := r.shippingMethodForText(ctx, methodID, false)
	if err != nil {
		return nil, err
	}
	return r.checkoutTexts(ctx, checkouttext.ShippingMethod, id)
}

func (r *queryResolver) PaymentMethodTranslations(ctx context.Context, channelID string, providerSlug string) ([]*model.CheckoutTextTranslation, error) {
	id, err := r.paymentMethodForText(ctx, channelID, providerSlug, false)
	if errors.Is(err, checkouttext.ErrPaymentMethodNotSetUp) {
		return []*model.CheckoutTextTranslation{}, nil // never enabled here - nothing to have translated yet
	}
	if err != nil {
		return nil, err
	}
	return r.checkoutTexts(ctx, checkouttext.PaymentMethod, id)
}
