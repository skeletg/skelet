// Package enroll is how core's domains hand a moment to the flow engine - each becomes an Enroll over the contract
package enroll

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/customer"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
	"github.com/skeletg/skelet/apps/backend/core/internal/signalsclient"
	"github.com/skeletg/skelet/apps/backend/core/lib/email"
	"github.com/skeletg/skelet/apps/backend/core/signalsapi"
)

// Moments are keyed by what they happened to, so a retry, a relayed handler or a re-listed cart starts one run
type Enroller struct{ client *signalsclient.Client }

func New(c *signalsclient.Client) *Enroller { return &Enroller{client: c} }

func (e *Enroller) enroll(ctx context.Context, trigger, key string, channelID, customerID uuid.UUID, to string, payload map[string]any) (int, error) {
	return e.client.Enroll(ctx, signalsclient.Enrollment{
		Trigger: trigger, ChannelID: channelID, CustomerID: customerID, Email: to, Payload: payload, Key: key,
	})
}

// Moments that must reach the shopper now send core's own mail on an unknown answer, unless some flow took them
func (e *Enroller) answered(ctx context.Context, trigger, key string, channelID, customerID uuid.UUID, to string, payload map[string]any) int {
	n, err := e.enroll(ctx, trigger, key, channelID, customerID, to, payload)
	switch {
	case err != nil && n == 0:
		slog.WarnContext(ctx, "flows: enroll failed, core sends its own mail", "trigger", trigger, "err", err)
	case err != nil:
		slog.ErrorContext(ctx, "flows: enroll failed", "trigger", trigger, "err", err)
	}
	return n
}

// The lifecycle events that start a run - core's events, so subscribed here and not by the engine
// customer.registered rides the outbox, so a suite that was down is asked again on the relay's next pass
func (e *Enroller) Subscribe(bus *events.Bus) {
	bus.Subscribe(customer.EventRegistered, func(ctx context.Context, ev events.Event) error {
		evt := ev.(*customer.CustomerRegistered)
		return e.OnCustomerRegistered(ctx, evt.ChannelID, evt.CustomerID)
	})
}

func moment(trigger string, parts ...string) string {
	return strings.Join(append([]string{trigger}, parts...), ":")
}

// A one-time link is the moment for account mail - the same link twice is one request, hashed because it's stored beside the run
func linkDigest(link string) string {
	sum := sha256.Sum256([]byte(link))
	return hex.EncodeToString(sum[:12])
}

// --- ordermail.FlowDispatcher: guests enroll keyed by the order email, so they get their receipt too ---

func (e *Enroller) OnOrderPlaced(ctx context.Context, channelID, customerID uuid.UUID, to string, orderID uuid.UUID, snap email.OrderSnapshot) int {
	return e.answered(ctx, signalsapi.TriggerOrderPlaced, moment(signalsapi.TriggerOrderPlaced, orderID.String()),
		channelID, customerID, to, signalsclient.OrderPayload(orderID, uuid.Nil, snap))
}

func (e *Enroller) OnOrderShipped(ctx context.Context, channelID, customerID uuid.UUID, to string, orderID, fulfillmentID uuid.UUID, snap email.OrderSnapshot) int {
	shipment := fulfillmentID
	if shipment == uuid.Nil {
		shipment = orderID
	}
	return e.answered(ctx, signalsapi.TriggerOrderShipped, moment(signalsapi.TriggerOrderShipped, shipment.String()),
		channelID, customerID, to, signalsclient.OrderPayload(orderID, fulfillmentID, snap))
}

func (e *Enroller) OnOrderCancelled(ctx context.Context, channelID, customerID uuid.UUID, to string, orderID uuid.UUID, snap email.OrderSnapshot) int {
	return e.answered(ctx, signalsapi.TriggerOrderCancelled, moment(signalsapi.TriggerOrderCancelled, orderID.String()),
		channelID, customerID, to, signalsclient.OrderPayload(orderID, uuid.Nil, snap))
}

// ref is the dedup reference (refund txn id or status) carried downstream
func (e *Enroller) OnPaymentRefunded(ctx context.Context, channelID, customerID uuid.UUID, to string, orderID uuid.UUID, ref string, snap email.OrderSnapshot) int {
	p := signalsclient.OrderPayload(orderID, uuid.Nil, snap)
	p[signalsapi.PayloadRefundRef] = ref
	return e.answered(ctx, signalsapi.TriggerPaymentRefunded, moment(signalsapi.TriggerPaymentRefunded, orderID.String(), ref),
		channelID, customerID, to, p)
}

// --- customer's account mail: the suite runs these inside the call, the one-time link has to go out now ---

// They start on the storefront, so the language the shopper is browsing in is the one the mail goes out in - no
// language says nothing, and the suite sends the email as written
func inLocale(ctx context.Context, p map[string]any) map[string]any {
	if l := locale.FromContext(ctx); l != "" {
		p[signalsapi.PayloadLocale] = l
	}
	return p
}

func (e *Enroller) OnEmailVerification(ctx context.Context, channelID, customerID uuid.UUID, verifyLink, storeName, firstName string) int {
	return e.answered(ctx, signalsapi.TriggerEmailVerification, moment(signalsapi.TriggerEmailVerification, customerID.String(), linkDigest(verifyLink)),
		channelID, customerID, "", inLocale(ctx, map[string]any{
			signalsapi.PayloadVerifyLink: verifyLink, signalsapi.PayloadStoreName: storeName, signalsapi.PayloadFirstName: firstName,
		}))
}

func (e *Enroller) OnPasswordReset(ctx context.Context, channelID, customerID uuid.UUID, resetLink, expiresIn, storeName, firstName string) int {
	return e.answered(ctx, signalsapi.TriggerPasswordReset, moment(signalsapi.TriggerPasswordReset, customerID.String(), linkDigest(resetLink)),
		channelID, customerID, "", inLocale(ctx, map[string]any{
			signalsapi.PayloadResetLink: resetLink, signalsapi.PayloadResetExpiresIn: expiresIn,
			signalsapi.PayloadStoreName: storeName, signalsapi.PayloadFirstName: firstName,
		}))
}

func (e *Enroller) OnSignupConfirmation(ctx context.Context, channelID uuid.UUID, to, confirmLink, expiresIn, storeName, firstName string) int {
	return e.answered(ctx, signalsapi.TriggerSignupConfirmation, moment(signalsapi.TriggerSignupConfirmation, linkDigest(confirmLink)),
		channelID, uuid.Nil, to, inLocale(ctx, map[string]any{
			signalsapi.PayloadConfirmLink: confirmLink, signalsapi.PayloadConfirmExpires: expiresIn,
			signalsapi.PayloadStoreName: storeName, signalsapi.PayloadFirstName: firstName,
		}))
}

// Keyed on the minute as well, so a burst of attempts is one mail and a later one is another
func (e *Enroller) OnAccountExists(ctx context.Context, channelID, customerID uuid.UUID, signInLink, forgotLink, storeName, firstName string) int {
	return e.answered(ctx, signalsapi.TriggerAccountExists, moment(signalsapi.TriggerAccountExists, customerID.String(), strconv.FormatInt(time.Now().Unix()/60, 10)),
		channelID, customerID, "", inLocale(ctx, map[string]any{
			signalsapi.PayloadSignInLink: signInLink, signalsapi.PayloadForgotLink: forgotLink,
			signalsapi.PayloadStoreName: storeName, signalsapi.PayloadFirstName: firstName,
		}))
}

// Every send is its own moment - an admin resending an offer means another mail
func (e *Enroller) OnCartOffer(ctx context.Context, channelID, customerID uuid.UUID, to string, cartID uuid.UUID, link, expiresAt, message, storeName, firstName string) int {
	return e.answered(ctx, signalsapi.TriggerCartOffer, moment(signalsapi.TriggerCartOffer, cartID.String(), strconv.FormatInt(time.Now().UnixNano(), 10)),
		channelID, customerID, to, map[string]any{
			signalsapi.PayloadCartID: cartID.String(), signalsapi.PayloadOfferLink: link, signalsapi.PayloadOfferExpires: expiresAt,
			signalsapi.PayloadOfferMessage: message, signalsapi.PayloadStoreName: storeName, signalsapi.PayloadFirstName: firstName,
		})
}

// --- the marketing moments core's domains and jobs raise ---
// No mail of core's to fall back on, so an unknown answer comes back as the error and the relay or the next tick asks again

// One registration per account, ever
func (e *Enroller) OnCustomerRegistered(ctx context.Context, channelID, customerID uuid.UUID) error {
	_, err := e.enroll(ctx, signalsapi.TriggerCustomerRegistered, moment(signalsapi.TriggerCustomerRegistered, customerID.String()), channelID, customerID, "", nil)
	return err
}

// A guest cart enrolls keyed by the email captured at checkout entry, so guest carts recover too
// lastActivity names the episode - a cart touched and left again is a new moment
func (e *Enroller) OnCartAbandoned(ctx context.Context, channelID, customerID uuid.UUID, to string, cartID uuid.UUID, lastActivity time.Time) error {
	_, err := e.enroll(ctx, signalsapi.TriggerCartAbandoned, moment(signalsapi.TriggerCartAbandoned, cartID.String(), strconv.FormatInt(lastActivity.Unix(), 10)),
		channelID, customerID, to, map[string]any{signalsapi.PayloadCartID: cartID.String()})
	return err
}

// Taken says a flow started on it - none did, and the cart goes to the usual recovery instead
func (e *Enroller) OnAssistedCartAbandoned(ctx context.Context, channelID, customerID uuid.UUID, to string, cartID uuid.UUID, lastActivity time.Time) (bool, error) {
	n, err := e.enroll(ctx, signalsapi.TriggerAssistedCartAbandoned, moment(signalsapi.TriggerAssistedCartAbandoned, cartID.String(), strconv.FormatInt(lastActivity.Unix(), 10)),
		channelID, customerID, to, map[string]any{signalsapi.PayloadCartID: cartID.String()})
	return n > 0, err
}

// The browsed product rides the run so the recovery email can show it through {{ product.* }}
func (e *Enroller) OnBrowseAbandoned(ctx context.Context, channelID, customerID uuid.UUID, pageKey, sku, name, image string, lastBrowseAt time.Time) error {
	_, err := e.enroll(ctx, signalsapi.TriggerBrowseAbandoned, moment(signalsapi.TriggerBrowseAbandoned, customerID.String(), strconv.FormatInt(lastBrowseAt.Unix(), 10)),
		channelID, customerID, "", map[string]any{
			signalsapi.PayloadPageKey: pageKey, signalsapi.PayloadSKU: sku, signalsapi.PayloadProductName: name, signalsapi.PayloadProductImage: image,
		})
	return err
}

// The notifier treats a zero as its cue to send the built-in notice - it keeps its own send-once record, so no key here
func (e *Enroller) OnBackInStock(ctx context.Context, channelID, customerID uuid.UUID, sku, name, image, url string) int {
	return e.answered(ctx, signalsapi.TriggerBackInStock, "", channelID, customerID, "", map[string]any{
		signalsapi.PayloadSKU: sku, signalsapi.PayloadProductName: name, signalsapi.PayloadProductImage: image, signalsapi.PayloadProductURL: url,
	})
}

// Two submissions of the same form are two moments
func (e *Enroller) OnFormSubmitted(ctx context.Context, channelID, customerID uuid.UUID, formSlug string) int {
	return e.answered(ctx, signalsapi.TriggerFormSubmitted, "", channelID, customerID, "", map[string]any{signalsapi.PayloadFormSlug: formSlug})
}
