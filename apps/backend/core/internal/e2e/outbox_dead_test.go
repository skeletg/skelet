package e2e

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/integration"
)

// Scenario: an event died, and somebody with scheduler.manage reads the list over the admin API and runs it again. The whole server answers here, so
// what is checked is what a resolver test cannot see: the audit trail says who ran it again, a refused attempt is on the trail as a failure, the
// refusal arrives with its code, and a caller without the permission gets FORBIDDEN and nothing else
func TestADeadEventIsRunAgainOverTheAdminAPIAndTheTrailSaysWhoDidIt(t *testing.T) {
	h := newHarness(t)
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()

	token := func(name string, permissions ...string) (uuid.UUID, string) {
		t.Helper()
		created, err := h.D.Integration.Create(h.Ctx, integration.CreateIntegrationInput{Name: name, Permissions: permissions})
		if err != nil {
			t.Fatalf("create integration: %v", err)
		}
		t.Cleanup(func() { _ = h.D.Integration.Delete(h.Ctx, created.Integration.ID) })
		return created.Integration.ID, created.RawToken
	}
	opsID, ops := token("e2e outbox operator", "scheduler.manage")
	_, reader := token("e2e outbox reader", "scheduler.view")

	// A type nothing subscribes to, so a later settle in this binary has nothing to dispatch for it
	eventType := "e2e.dead." + uuid.NewString()[:8]
	var id uuid.UUID
	if err := h.D.DB.QueryRowContext(h.Ctx, `INSERT INTO event_outbox (event_type, payload, attempts, dead_at, last_error, request_id)
		VALUES ($1, '{"card":"the payload"}'::jsonb, 10, NOW(), 'subscribers kept failing: smtp down', 'req-e2e') RETURNING id`, eventType).Scan(&id); err != nil {
		t.Fatalf("seed dead event: %v", err)
	}
	t.Cleanup(func() { _, _ = h.D.DB.ExecContext(h.Ctx, `DELETE FROM event_outbox WHERE id = $1`, id) })
	audited := func(action string, success bool) int {
		t.Helper()
		var n int
		if err := h.D.DB.QueryRowContext(h.Ctx, `SELECT count(*) FROM audit_log WHERE action = $1 AND integration_id = $2 AND success = $3`, action, opsID, success).Scan(&n); err != nil {
			t.Fatalf("read audit log: %v", err)
		}
		return n
	}

	data, errs := h.adminGqlPost(t, ts, ops, `query { deadOutboxEvents { id eventType attempts lastError requestId diedAt createdAt } }`)
	if len(errs) > 0 {
		t.Fatalf("the list: %v", errs)
	}
	var listed map[string]any
	for _, e := range data["deadOutboxEvents"].([]any) {
		if row := e.(map[string]any); row["id"] == id.String() {
			listed = row
		}
	}
	if listed == nil || listed["eventType"] != eventType || listed["lastError"] != "subscribers kept failing: smtp down" || listed["requestId"] != "req-e2e" || listed["attempts"] != float64(10) {
		t.Fatalf("the dead event is listed as %v", listed)
	}
	if _, errs = h.adminGqlPost(t, ts, ops, `query { deadOutboxEvents { payload } }`); len(errs) == 0 {
		t.Error("the list offers the payload")
	}

	for _, q := range []string{`query { deadOutboxEvents { id } }`, fmt.Sprintf(`mutation E2ERetryDenied { retryDeadOutboxEvent(id: %q) }`, id)} {
		if _, errs = h.adminGqlPost(t, ts, reader, q); len(errs) != 1 || errs[0] != "forbidden" {
			t.Errorf("%s as a token without scheduler.manage: %v, want the one refusal, forbidden", q, errs)
		}
	}

	if data, errs = h.adminGqlPost(t, ts, ops, fmt.Sprintf(`mutation E2ERetryDead { retryDeadOutboxEvent(id: %q) }`, id)); len(errs) > 0 || data["retryDeadOutboxEvent"] != true {
		t.Fatalf("the retry: %v, %v", data, errs)
	}
	var dead bool
	var attempts int
	if err := h.D.DB.QueryRowContext(h.Ctx, `SELECT dead_at IS NOT NULL, attempts FROM event_outbox WHERE id = $1`, id).Scan(&dead, &attempts); err != nil || dead || attempts != 0 {
		t.Errorf("after the retry: dead = %v, attempts = %d, %v - want the row back in the queue", dead, attempts, err)
	}
	if n := audited("E2ERetryDead", true); n != 1 {
		t.Errorf("audit rows for the retry, by the token that ran it = %d, want 1", n)
	}

	// The same event again: it is not dead any more
	if _, errs = h.adminGqlPost(t, ts, ops, fmt.Sprintf(`mutation E2ERetryTwice { retryDeadOutboxEvent(id: %q) }`, id)); len(errs) != 1 || !strings.Contains(errs[0], "not dead") {
		t.Errorf("the second retry: %v, want the OUTBOX_EVENT_NOT_DEAD sentence", errs)
	}
	if n := audited("E2ERetryTwice", false); n != 1 {
		t.Errorf("audit rows for the refused retry = %d, want 1, as a failure", n)
	}
}
