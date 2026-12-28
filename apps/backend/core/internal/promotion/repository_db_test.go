package promotion

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

func seedChannel(t *testing.T, conn *sql.DB) uuid.UUID {
	t.Helper()
	ch := uuid.New()
	if _, err := conn.Exec(`INSERT INTO channels (id, slug, name, currency_code) VALUES ($1, $2, 'promo', 'USD')`, ch, "promo-"+ch.String()[:8]); err != nil {
		t.Fatal(err)
	}
	return ch
}

func seedRule(t *testing.T, repo Repository, channelID *uuid.UUID) Rule {
	t.Helper()
	r, err := repo.CreateRule(context.Background(), Rule{Slug: "r-" + uuid.NewString()[:8], Name: "R", IsActive: true, StopAfterApply: StopNone, ChannelID: channelID})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type failingActions struct{ Repository }

func (f failingActions) WithTx(t *sql.Tx) Repository { return failingActions{f.Repository.WithTx(t)} }
func (failingActions) ReplaceRuleActions(context.Context, uuid.UUID, []Action) error {
	return errors.New("actions write failed")
}

// Every cart evaluation reads a rule's conditions - an edit that cleared them and then failed left "gold tier only, 50% off" open to everyone
func TestARuleEditIsAllOrNothing(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	rule := seedRule(t, repo, nil)
	if err := repo.ReplaceRuleConditions(ctx, rule.ID, []Condition{{Type: "core.customer_group", Params: json.RawMessage(`{"slugs":["gold"]}`)}}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(failingActions{repo})
	svc.SetTx(txrunner.New(conn))
	none, noActions := []Condition{}, []Action{}
	if _, err := svc.UpdateRule(ctx, UpdateRuleInput{Rule: rule, Conditions: &none, Actions: &noActions}); err == nil {
		t.Fatal("a failed actions write reported success")
	}
	conds, err := repo.ListConditionsByRule(ctx, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(conds) != 1 {
		t.Errorf("the rule has %d conditions after a failed edit, want its original 1", len(conds))
	}
}

// A guest has no account to count against, so the order email is the shopper - a once-per-customer code was reusable by checking out as a guest
func TestShopperRedemptionsCountAGuestByOrderEmail(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	ch := seedChannel(t, conn)
	rule := seedRule(t, repo, &ch)
	code, err := repo.CreateCode(ctx, Code{RuleID: rule.ID, Code: "once-" + uuid.NewString()[:6], IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	var orderID uuid.UUID
	if err := conn.QueryRow(`INSERT INTO orders (channel_id, currency_code, email) VALUES ($1, 'USD', ' Guest@Example.test ') RETURNING id`, ch).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordRedemption(ctx, rule.ID, &code.ID, nil, orderID, 500); err != nil {
		t.Fatal(err)
	}
	byRule, byCode, err := repo.ShopperRedemptions(ctx, NewShopper(nil, "guest@example.TEST"), &ch, []uuid.UUID{rule.ID}, []uuid.UUID{code.ID})
	if err != nil {
		t.Fatal(err)
	}
	if byRule[rule.ID] != 1 || byCode[code.ID] != 1 {
		t.Errorf("guest counts rule=%d code=%d, want 1 and 1", byRule[rule.ID], byCode[code.ID])
	}
	stranger := uuid.New()
	byRule, _, err = repo.ShopperRedemptions(ctx, NewShopper(&stranger, "other@example.test"), &ch, []uuid.UUID{rule.ID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if byRule[rule.ID] != 0 {
		t.Errorf("another shopper counted %d of the guest's redemptions", byRule[rule.ID])
	}
}

// Paged in SQL - filtering a page after LIMIT left a scoped admin an empty first page with their rules unreachable behind it
func TestListRulesPagesThroughOnlyTheScope(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	a, b := seedChannel(t, conn), seedChannel(t, conn)
	mine := []uuid.UUID{seedRule(t, repo, &a).ID, seedRule(t, repo, &a).ID}
	other := seedRule(t, repo, &b).ID
	global := seedRule(t, repo, nil).ID

	page, total, err := repo.ListRules(ctx, RuleFilter{ChannelIDs: []uuid.UUID{a}}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(page) != 1 || !slices.Contains(mine, page[0].ID) {
		t.Errorf("scoped page 2: total %d, %d rows - want 2 and one of the channel's own", total, len(page))
	}
	withGlobal, _, err := repo.ListRules(ctx, RuleFilter{ChannelIDs: []uuid.UUID{a}, IncludeGlobal: true}, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, len(withGlobal))
	for i, r := range withGlobal {
		ids[i] = r.ID
	}
	if !slices.Contains(ids, global) || slices.Contains(ids, other) {
		t.Errorf("channel + global listing: global %v, other channel %v - want true, false", slices.Contains(ids, global), slices.Contains(ids, other))
	}
}

// ApplyCode uppercases what the shopper types, so every write has to store that form or the code can never be redeemed
func TestCodeWritesStoreTheRedeemableForm(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	rule := seedRule(t, repo, nil)
	sfx := uuid.NewString()[:6]
	first, err := repo.CreateCode(ctx, Code{RuleID: rule.ID, Code: "  welcome-" + sfx + " ", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if first.Code != normalizeCode("WELCOME-"+sfx) {
		t.Errorf("stored %q", first.Code)
	}
	second, err := repo.CreateCode(ctx, Code{RuleID: rule.ID, Code: "other-" + sfx, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	second.Code = "welcome-" + sfx
	if _, err := repo.UpdateCode(ctx, second); !errors.Is(err, ErrCodeTaken) {
		t.Errorf("renaming onto a taken code: %v, want ErrCodeTaken", err)
	}

	// the import counts a row as created when it reads it, so a code another rule owns comes back as that row's error
	other := seedRule(t, repo, nil)
	im := &codeImporter{svc: NewService(repo), rule: other}
	for i, c := range []string{"welcome-" + sfx, "fresh-" + sfx} {
		row := dataio.NewRow()
		row.Line = i + 2
		row.Set(colCode, c)
		if _, err := im.Row(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	errs, err := im.Finish(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 1 || errs[0].Line != 2 {
		t.Errorf("import errors %+v, want one for line 2, the taken code", errs)
	}
}

// The codes table pages on the server, so its search and Active filter must narrow the total too - not just the page
func TestCodeSearchNarrowsTheTotal(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	rule := seedRule(t, repo, nil)
	for _, c := range []Code{{Code: "SPRING-1", IsActive: true}, {Code: "SPRING-2", IsActive: false}, {Code: "AUTUMN-1", IsActive: true}} {
		c.RuleID = rule.ID
		if _, err := repo.CreateCode(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	active := true
	for _, tc := range []struct {
		search string
		active *bool
		want   int32
	}{{"", nil, 3}, {"spring", nil, 2}, {"spring", &active, 1}, {"", &active, 2}, {"winter", nil, 0}} {
		codes, total, err := repo.ListCodesByRule(ctx, rule.ID, tc.search, tc.active, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if total != tc.want || len(codes) != min(1, int(tc.want)) {
			t.Errorf("search %q active %v: %d rows of %d total, want %d total", tc.search, tc.active, len(codes), total, tc.want)
		}
	}
}

// Renaming a rule onto a slug its channel already has, or moving it to a channel that has it, came back as an internal error - only
// creating a rule knew the clash by name
func TestUpdateRuleSlugClash(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	svc := NewService(repo)
	svc.SetTx(txrunner.New(conn))
	here, there := seedChannel(t, conn), seedChannel(t, conn)
	taken := seedRule(t, repo, &here)

	renamed := seedRule(t, repo, &here)
	renamed.Slug = taken.Slug
	if _, err := svc.UpdateRule(ctx, UpdateRuleInput{Rule: renamed}); !errors.Is(err, ErrSlugTaken) {
		t.Errorf("a rename onto a slug the channel has: err = %v, want ErrSlugTaken", err)
	}

	// The same slug on another channel is fine until the rule moves next to its namesake
	moved := seedRule(t, repo, &there)
	moved.Slug = taken.Slug
	moved, err := svc.UpdateRule(ctx, UpdateRuleInput{Rule: moved})
	if err != nil {
		t.Fatalf("the same slug on another channel: %v", err)
	}
	moved.ChannelID = &here
	if _, err := svc.UpdateRule(ctx, UpdateRuleInput{Rule: moved}); !errors.Is(err, ErrSlugTaken) {
		t.Errorf("a move to a channel that has the slug: err = %v, want ErrSlugTaken", err)
	}
}

// A cart that had a code go stale before the codes existed still has the sentence in its row - no migration rewrites it
func TestAStoredSentenceReadsAsItsCode(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	ch := seedChannel(t, conn)
	var cartID uuid.UUID
	if err := conn.QueryRow(`INSERT INTO carts (channel_id) VALUES ($1) RETURNING id`, ch).Scan(&cartID); err != nil {
		t.Fatal(err)
	}
	for sentence, want := range map[string]string{"usage limit reached": InvalidUsageLimitReached, "expired": InvalidExpired} {
		rule := seedRule(t, repo, &ch)
		if _, err := conn.Exec(`INSERT INTO cart_applied_codes (cart_id, rule_id, invalidated_reason) VALUES ($1, $2, $3)`, cartID, rule.ID, sentence); err != nil {
			t.Fatal(err)
		}
		rows, err := repo.ListCartAppliedCodes(ctx, cartID)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(rows, func(r AppliedCodeRecord) bool { return r.RuleID == rule.ID })
		if i < 0 || rows[i].InvalidatedCode != want {
			t.Errorf("a row holding %q reads as %+v, want %s", sentence, rows, want)
		}
		// From here on the row is written with the code
		if err := repo.MarkCartCodeInvalidated(ctx, cartID, rule.ID, want); err != nil {
			t.Fatal(err)
		}
		var stored string
		if err := conn.QueryRow(`SELECT invalidated_reason FROM cart_applied_codes WHERE cart_id = $1 AND rule_id = $2`, cartID, rule.ID).Scan(&stored); err != nil || stored != want {
			t.Errorf("the row now holds %q (%v), want %s", stored, err, want)
		}
	}
}

// A code was unique across the install, so two markets could not each run WELCOME. It is unique per channel now - and a global
// rule's code, which every channel can redeem, still shares a word with nobody
func TestCodesPerChannel(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	svc := NewService(repo)
	svc.SetTx(txrunner.New(conn))
	chA, chB, chC := seedChannel(t, conn), seedChannel(t, conn), seedChannel(t, conn)
	onA, alsoOnA, onB := seedRule(t, repo, &chA), seedRule(t, repo, &chA), seedRule(t, repo, &chB)
	global, alsoGlobal := seedRule(t, repo, nil), seedRule(t, repo, nil)
	sfx := "-" + strings.ToUpper(uuid.NewString()[:6])
	welcome, everywhere, fresh, spare := "WELCOME"+sfx, "EVERYWHERE"+sfx, "FRESH"+sfx, "SPARE"+sfx

	create := func(r Rule, code string) (Code, error) {
		return svc.CreateCode(ctx, Code{RuleID: r.ID, Code: code, IsActive: true})
	}
	mustCreate := func(r Rule, code string) Code {
		t.Helper()
		c, err := create(r, code)
		if err != nil {
			t.Fatalf("create %s: %v", code, err)
		}
		return c
	}
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrCodeTaken) {
			t.Errorf("%s: err = %v, want ErrCodeTaken", what, err)
		}
	}

	// The same word on two channels, and each channel reads its own
	a := mustCreate(onA, welcome)
	b := mustCreate(onB, strings.ToLower(welcome))
	for _, c := range []struct {
		name    string
		channel *uuid.UUID
		want    uuid.UUID
	}{{"channel A", &chA, a.ID}, {"channel B", &chB, b.ID}} {
		got, err := repo.GetCodeByCode(ctx, c.channel, welcome)
		if err != nil || got.ID != c.want {
			t.Errorf("%s reads %s as %v (%v), want its own code", c.name, welcome, got.ID, err)
		}
	}
	for name, channel := range map[string]*uuid.UUID{"a channel with no such code": &chC, "no channel": nil} {
		if _, err := repo.GetCodeByCode(ctx, channel, welcome); !errors.Is(err, ErrCodeNotFound) {
			t.Errorf("%s reads another channel's code: err = %v, want ErrCodeNotFound", name, err)
		}
	}

	// Refused within one channel, on the same rule and on its neighbour
	_, err := create(onA, welcome)
	refused("the same code twice on one rule", err)
	_, err = create(alsoOnA, welcome)
	refused("the same code on another rule of the channel", err)

	// A global rule's code is every channel's, so it blocks them all - and any channel's code blocks a global rule
	_, err = create(global, welcome)
	refused("a global rule taking a channel's code", err)
	g := mustCreate(global, everywhere)
	_, err = create(onA, everywhere)
	refused("a channel taking a global rule's code", err)
	_, err = create(alsoGlobal, everywhere)
	refused("two global rules sharing a code", err)
	for name, channel := range map[string]*uuid.UUID{"channel A": &chA, "channel C": &chC, "no channel": nil} {
		if got, err := repo.GetCodeByCode(ctx, channel, everywhere); err != nil || got.ID != g.ID {
			t.Errorf("%s reads the global code as %v (%v), want it", name, got.ID, err)
		}
	}

	// A rename is held to the same rule, and leaves its own row out of the question
	other := mustCreate(alsoOnA, spare)
	other.Code = welcome
	_, err = svc.UpdateCode(ctx, other)
	refused("a rename onto the channel's code", err)
	other.Code = everywhere
	_, err = svc.UpdateCode(ctx, other)
	refused("a rename onto a global code", err)
	other.Code = spare
	once := int32(1)
	other.MaxUses = &once
	if _, err := svc.UpdateCode(ctx, other); err != nil {
		t.Errorf("an edit that keeps the code: %v", err)
	}
	onlyB := mustCreate(onB, "ONLYB"+sfx)
	other.Code = onlyB.Code
	if _, err := svc.UpdateCode(ctx, other); err != nil {
		t.Errorf("a rename onto a word only another channel has: %v", err)
	}
	other.Code = spare
	if _, err := svc.UpdateCode(ctx, other); err != nil {
		t.Fatalf("rename back: %v", err)
	}

	// The generator and the import insert in batches, and skip what the rule may not take instead of failing the batch
	got, err := svc.insertCodes(ctx, alsoOnA.ID, []string{welcome, everywhere, fresh, fresh})
	if err != nil || !slices.Equal(got, []string{fresh}) {
		t.Errorf("a channel rule's batch inserted %v (%v), want only %s", got, err, fresh)
	}
	got, err = svc.insertCodes(ctx, alsoGlobal.ID, []string{welcome, onlyB.Code, everywhere, "G" + fresh})
	if err != nil || !slices.Equal(got, []string{"G" + fresh}) {
		t.Errorf("a global rule's batch inserted %v (%v), want only G%s", got, err, fresh)
	}
	im := &codeImporter{svc: svc, rule: onB}
	for i, c := range []string{welcome, everywhere, fresh} { // B has the first, a global rule the second; the third is only A's
		row := dataio.NewRow()
		row.Line = i + 2
		row.Set(colCode, c)
		if _, err := im.Row(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	rowErrs, err := im.Finish(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rowErrs) != 2 || rowErrs[0].Line != 2 || rowErrs[1].Line != 3 {
		t.Errorf("import errors %+v, want lines 2 and 3 - the two taken codes", rowErrs)
	}

	// A rule takes its codes along when it changes channel, so the move is refused where one of them is taken
	move := func(r Rule, to *uuid.UUID) error {
		r.ChannelID = to
		_, err := svc.UpdateRule(ctx, UpdateRuleInput{Rule: r})
		return err
	}
	refused("moving a rule to a channel that has its code", move(onB, &chA))
	refused("moving a rule to every channel while a channel has its code", move(onA, nil))
	if err := move(global, &chC); err != nil {
		t.Errorf("moving a rule where none of its codes is taken: %v", err)
	}
	if moved, err := repo.GetCodeByCode(ctx, &chC, everywhere); err != nil || moved.ID != g.ID {
		t.Errorf("after the move channel C reads the code as %v (%v), want it", moved.ID, err)
	}
	if _, err := repo.GetCodeByCode(ctx, &chA, everywhere); !errors.Is(err, ErrCodeNotFound) {
		t.Errorf("after the move channel A still reads the code: err = %v", err)
	}
	// The word is free on the other channels again
	mustCreate(onA, everywhere)

	var stray int
	if err := conn.QueryRow(`SELECT count(*) FROM promotion_codes c JOIN promotion_rules r ON r.id = c.rule_id WHERE c.channel_id IS DISTINCT FROM r.channel_id`).Scan(&stray); err != nil {
		t.Fatal(err)
	}
	if stray != 0 {
		t.Errorf("%d code rows disagree with their rule's channel", stray)
	}
}

// A limit counted a guest's order email across every channel, so "once per customer" on a rule all stores run was once in total. It
// counts the cart's channel's orders only - by the account or the order email, as before
func TestShopperRedemptionsPerChannel(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	here, there := seedChannel(t, conn), seedChannel(t, conn)
	rule := seedRule(t, repo, nil)
	code, err := repo.CreateCode(ctx, Code{RuleID: rule.ID, Code: "each-" + uuid.NewString()[:6], IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	var groupID, customerID uuid.UUID
	if err := conn.QueryRow(`SELECT id FROM customer_groups ORDER BY created_at LIMIT 1`).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(`INSERT INTO customers (email, password_hash, customer_group_id, channel_id) VALUES ($1, 'x', $2, $3) RETURNING id`,
		"member-"+uuid.NewString()[:8]+"@example.test", groupID, here).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	order := func(channel uuid.UUID, email string, customer *uuid.UUID) uuid.UUID {
		t.Helper()
		var orderID uuid.UUID
		if err := conn.QueryRow(`INSERT INTO orders (channel_id, currency_code, email, customer_id) VALUES ($1, 'USD', $2, $3) RETURNING id`, channel, email, customer).Scan(&orderID); err != nil {
			t.Fatal(err)
		}
		if err := repo.RecordRedemption(ctx, rule.ID, &code.ID, customer, orderID, 500); err != nil {
			t.Fatal(err)
		}
		return orderID
	}
	order(here, "Guest@Example.test", nil)
	order(here, "guest@example.test", nil)
	order(there, "guest@example.test", nil)
	order(here, "member@example.test", &customerID)
	// An order that is gone took its channel with it - its redemption stays, and counts for no channel
	gone := order(here, "member@example.test", &customerID)
	if _, err := conn.Exec(`DELETE FROM orders WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}

	guest, member := NewShopper(nil, "guest@example.test"), NewShopper(&customerID, "")
	for _, c := range []struct {
		name    string
		sh      Shopper
		channel *uuid.UUID
		want    int32
	}{
		{"a guest on the channel with two of their orders", guest, &here, 2},
		{"the same guest on the other channel", guest, &there, 1},
		{"the guest with no channel, every order", guest, nil, 3},
		{"an account on its channel", member, &here, 1},
		{"the account on a channel it never ordered on", member, &there, 0},
		{"the account with no channel, the deleted order's redemption too", member, nil, 2},
	} {
		byRule, byCode, err := repo.ShopperRedemptions(ctx, c.sh, c.channel, []uuid.UUID{rule.ID}, []uuid.UUID{code.ID})
		if err != nil {
			t.Fatal(err)
		}
		if byRule[rule.ID] != c.want || byCode[code.ID] != c.want {
			t.Errorf("%s: rule=%d code=%d, want %d each", c.name, byRule[rule.ID], byCode[code.ID], c.want)
		}
	}
}
