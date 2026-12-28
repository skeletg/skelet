package promotion

import (
	"context"
	"testing"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// A translation is often half filled in - a label and no terms, or no pill. Read row by row, the Austrian page then showed its own
// label over empty terms while German had them; read field by field, each comes from the first rung of the ladder that has it
func TestLocalizedContentsPicksPerField(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := NewRepository(db.New(conn))
	svc := NewService(repo)
	ladder := []string{"de-at", "de", "fr", "en"}
	svc.SetLocaleChain(func(context.Context, string) []string { return ladder })

	write := func(rule Rule, locale, label, terms, pill string) {
		t.Helper()
		if _, err := repo.UpsertRuleContent(ctx, RuleContentInput{RuleID: rule.ID, Locale: locale, Label: label, Terms: terms, PillText: &pill}); err != nil {
			t.Fatal(err)
		}
	}
	split := seedRule(t, repo, nil)
	write(split, "de-at", "Aktion", "", "")
	write(split, "de", "Angebot", "Solange der Vorrat reicht", "")
	write(split, "en", "Offer", "While stocks last", "Sale")

	blank := seedRule(t, repo, nil)
	write(blank, "de-at", "   ", "", " ")
	write(blank, "fr", "Offre", "", "Soldes")

	lastRung := seedRule(t, repo, nil)
	write(lastRung, "en", "Clearance", "Ends Sunday", "")

	offLadder := seedRule(t, repo, nil)
	write(offLadder, "it", "Offerta", "Fino a esaurimento", "Saldi")

	unworded := seedRule(t, repo, nil)

	got, err := svc.LocalizedContents(ctx, []uuid.UUID{split.ID, blank.ID, lastRung.ID, offLadder.ID, unworded.ID}, "de-at")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		rule Rule
		want LocalizedContent
	}{
		{"the label from the first rung, the terms from the next one that has them, the pill from the last", split, LocalizedContent{Label: "Aktion", Terms: "Solange der Vorrat reicht", PillText: "Sale"}},
		{"a blank label or pill is none", blank, LocalizedContent{Label: "Offre", PillText: "Soldes"}},
		{"only the last rung has wording", lastRung, LocalizedContent{Label: "Clearance", Terms: "Ends Sunday"}},
		{"wording in a locale off the ladder", offLadder, LocalizedContent{}},
		{"no wording at all", unworded, LocalizedContent{}},
	} {
		if got[c.rule.ID] != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got[c.rule.ID], c.want)
		}
	}
	if _, ok := got[unworded.ID]; ok {
		t.Error("a rule worded on no rung is in the answer - callers read absence as \"use the rule's own label\"")
	}

	// With no ladder wired, a translation is read in the asked locale and nowhere else
	plain := NewService(repo)
	one, err := plain.LocalizedContents(ctx, []uuid.UUID{split.ID, lastRung.ID}, " DE ")
	if err != nil {
		t.Fatal(err)
	}
	if want := (LocalizedContent{Label: "Angebot", Terms: "Solange der Vorrat reicht"}); one[split.ID] != want || len(one) != 1 {
		t.Errorf("no ladder, asked for DE: %+v, want only %+v", one, want)
	}
}
