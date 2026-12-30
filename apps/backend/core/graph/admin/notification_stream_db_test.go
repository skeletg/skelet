package admin

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/notification"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// The connection's own context, carrying the signed-in admin the way the middleware puts one there
type signedInAs struct {
	context.Context
	admin context.Context
}

func (s signedInAs) Value(key any) any {
	if v := s.admin.Value(key); v != nil {
		return v
	}
	return s.Context.Value(key)
}

type notificationStream struct {
	t   *testing.T
	sub *client.Subscription
}

// The title of the next notification the stream delivers, or the error it ended with
func (s notificationStream) next() (string, error) {
	s.t.Helper()
	type answer struct {
		title string
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		var got struct {
			NotificationAdded struct{ ID, Title string }
		}
		err := s.sub.Next(&got)
		done <- answer{got.NotificationAdded.Title, err}
	}()
	select {
	case a := <-done:
		return a.title, a.err
	case <-time.After(10 * time.Second):
		s.t.Fatal("the stream delivered nothing and did not end")
		return "", nil
	}
}

// One admin's stream meets a notification its goroutine panics on. That stream ends with an error the dashboard can read, the panic is logged once with its
// stack, and the other admin's stream - on the same process, which is still here - keeps delivering
func TestAPanicInOneAdminsNotificationStreamClosesItWithAnErrorAndLeavesTheOthersOpen(t *testing.T) {
	f := newEscalationFixture(t)
	hub := notification.NewHub(nil)
	f.r.NotificationHub = hub
	on := func(slug string) adminpkg.RolePermissionScopeInput {
		return adminpkg.RolePermissionScopeInput{PermissionSlug: slug}
	}
	role := f.role(t, on("notifications.view"), on(notification.PermOrders))
	unlucky, unluckyCtx := f.admin(t, role)
	_, otherCtx := f.admin(t, role)

	wire := notifWire
	notifWire = func(n notification.Notification) *model.AdminNotification {
		if n.Title == "poison" {
			panic("a notification this stream cannot render")
		}
		return wire(n)
	}
	t.Cleanup(func() { notifWire = wire })

	open := func(as context.Context) notificationStream {
		srv := handler.New(NewExecutableSchema(Config{Resolvers: f.r.Resolver}))
		srv.AddTransport(transport.Websocket{
			KeepAlivePingInterval: 10 * time.Second,
			InitFunc: func(ctx context.Context, _ transport.InitPayload) (context.Context, *transport.InitPayload, error) {
				return signedInAs{Context: ctx, admin: as}, nil, nil
			},
		})
		sub := client.New(srv).Websocket(`subscription { notificationAdded { id title } }`)
		t.Cleanup(func() { _ = sub.Close() })
		return notificationStream{t: t, sub: sub}
	}
	a, b := open(unluckyCtx), open(otherCtx)

	ctx := context.Background()
	order := func(title string) notification.Notification {
		return notification.Notification{Category: "orders", Severity: "info", Title: title, RequiredPermission: notification.PermOrders}
	}
	for deadline := time.Now().Add(10 * time.Second); hub.Listeners() < 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d of 2 streams subscribed", hub.Listeners())
		}
	}
	hub.Publish(ctx, order("before the panic"))
	for name, s := range map[string]notificationStream{"the unlucky admin's": a, "the other admin's": b} {
		if title, err := s.next(); err != nil || title != "before the panic" {
			t.Fatalf("%s stream answered %q, %v before anything went wrong", name, title, err)
		}
	}

	logs := applogtest.Capture(t)
	poison := order("poison")
	poison.RecipientAdminID = &unlucky // only this admin's stream is handed it
	hub.Publish(ctx, poison)

	title, err := a.next()
	if err == nil {
		t.Fatalf("the stream that panicked delivered %q and stayed open", title)
	}
	if !strings.Contains(err.Error(), "internal error") || !strings.Contains(err.Error(), `"INTERNAL"`) {
		t.Errorf("the stream ended with %v, want the INTERNAL error", err)
	}
	if strings.Contains(err.Error(), "cannot render") {
		t.Errorf("the panic's own words reached the admin: %v", err)
	}

	hub.Publish(ctx, order("after the panic"))
	if title, err := b.next(); err != nil || title != "after the panic" {
		t.Errorf("the other admin's stream answered %q, %v", title, err)
	}

	panics := logs.Named("goroutine panicked")
	if len(panics) != 1 || panics[0].Level != slog.LevelError || panics[0].Text("what") != "admin notification stream" ||
		panics[0].Text("panic") != "a notification this stream cannot render" || panics[0].Text("stack") == "" {
		t.Errorf("want one panic record for the stream, with its stack; logged:\n%s", logs)
	}
	if n := hub.Listeners(); n != 1 {
		t.Errorf("%d listeners left on the hub, want the one stream still open", n)
	}
}

// Outside the websocket transport there is nowhere to put the error: the helper must not turn one panic into two
func TestAStreamThatFailsOutsideTheTransportJustEnds(t *testing.T) {
	subscriptionFailed(context.Background())
}
