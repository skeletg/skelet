package companyreview

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 5.1, 5.8: a channel starts with nothing to rate, and what an admin adds is stored for that channel in the order given
func TestAChannelsAspectsAreSavedInOrder(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch := f.channel()

	if got, err := f.svc.ActiveAspects(ctx, ch); err != nil || len(got) != 0 {
		t.Fatalf("a new channel's aspects = %v, %v - want none", got, err)
	}
	saved, err := f.svc.SaveAspects(ctx, ch, []AspectInput{
		{Labels: map[string]string{"en": "Delivery"}, IsRequired: true},
		{Labels: map[string]string{"en": "Packaging"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 || saved[0].Labels["en"] != "Delivery" || saved[1].Labels["en"] != "Packaging" {
		t.Fatalf("saved = %+v, want Delivery then Packaging", saved)
	}
	if !saved[0].IsRequired || saved[1].IsRequired || saved[0].ChannelID != ch || !saved[0].Active() {
		t.Errorf("saved = %+v, want Delivery required, Packaging not, both active on the channel", saved)
	}

	// Sent back the other way round, with one relabelled and no longer required
	set := asInput(saved)
	set[0], set[1] = set[1], set[0]
	set[1].Labels = map[string]string{"en": "Shipping"}
	set[1].IsRequired = false
	again, err := f.svc.SaveAspects(ctx, ch, set)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 2 || again[0].Labels["en"] != "Packaging" || again[1].Labels["en"] != "Shipping" || again[1].IsRequired {
		t.Errorf("after reorder = %+v, want Packaging then Shipping, neither required", again)
	}
	if again[1].ID != saved[0].ID {
		t.Error("relabelling made a new aspect instead of changing the one it had")
	}
}

// 5.2: a label per locale, and a locale's code is one locale however it is spelled
func TestAspectLabelsAreKeptPerLocaleWhateverTheCase(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch := f.channel("en", "de")

	saved, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"EN": " Delivery ", "De": "Lieferung"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := saved[0].Labels; len(got) != 2 || got["en"] != "Delivery" || got["de"] != "Lieferung" {
		t.Fatalf("labels = %v, want en and de, lowercase and trimmed", got)
	}

	// The same locale spelled another way replaces its label, and a locale left out is removed
	set := asInput(saved)
	set[0].Labels = map[string]string{"en": "Delivery", "DE": "Zustellung"}
	saved, err = f.svc.SaveAspects(ctx, ch, set)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved[0].Labels; len(got) != 2 || got["de"] != "Zustellung" {
		t.Errorf("after relabelling = %v, want one German label", got)
	}
	set = asInput(saved)
	set[0].Labels = map[string]string{"en": "Delivery", "de": "  "}
	if saved, err = f.svc.SaveAspects(ctx, ch, set); err != nil {
		t.Fatal(err)
	}
	if got := saved[0].Labels; len(got) != 1 || got["en"] != "Delivery" {
		t.Errorf("after blanking German = %v, want English only", got)
	}
	if n := f.count(`SELECT COUNT(*) FROM company_review_aspect_labels WHERE aspect_id = $1`, saved[0].ID); n != 1 {
		t.Errorf("%d label rows left, want 1", n)
	}
}

// 5.3: an aspect is never left without a name in the channel's default language
func TestAnAspectNeedsALabelInTheChannelsDefaultLocale(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch := f.channel("de", "en")

	if _, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"en": "Delivery"}}}); !errors.Is(err, ErrAspectLabelRequired) {
		t.Fatalf("an aspect with no German label on a German channel: err = %v, want ErrAspectLabelRequired", err)
	}
	saved, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"de": "Lieferung", "en": "Delivery"}}})
	if err != nil {
		t.Fatal(err)
	}
	set := asInput(saved)
	set[0].Labels = map[string]string{"en": "Delivery"}
	if _, err := f.svc.SaveAspects(ctx, ch, set); !errors.Is(err, ErrAspectLabelRequired) {
		t.Errorf("removing the default label: err = %v, want ErrAspectLabelRequired", err)
	}
	if got, _ := f.svc.Aspects(ctx, ch); len(got) != 1 || got[0].Labels["de"] != "Lieferung" {
		t.Errorf("after the refused save = %+v, want the aspect as it was", got)
	}
	long := strings.Repeat("ž", MaxAspectLabelLen)
	if _, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"de": long}}}); err != nil {
		t.Errorf("a label of %d two-byte characters: %v, want it taken", MaxAspectLabelLen, err)
	}
	if _, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"de": long + "ž"}}}); !errors.Is(err, ErrFieldTooLong) {
		t.Errorf("a label one character over: err = %v, want ErrFieldTooLong", err)
	}
}

// 5.4, 4.3: retiring takes an aspect off the form and keeps what buyers already said about it
func TestRetiringAnAspectKeepsItsRatings(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch := f.channel()
	saved, err := f.svc.SaveAspects(ctx, ch, []AspectInput{
		{Labels: map[string]string{"en": "Delivery"}},
		{Labels: map[string]string{"en": "Packaging"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	delivery := byLabel(saved, "en")["Delivery"]
	f.reviewRating(ch, map[uuid.UUID]int{delivery.ID: 4})

	set := asInput(saved)
	set[0].Retired = true
	saved, err = f.svc.SaveAspects(ctx, ch, set)
	if err != nil {
		t.Fatal(err)
	}
	retired := byLabel(saved, "en")["Delivery"]
	if retired.Active() || retired.RatingCount != 1 {
		t.Errorf("retired aspect = %+v, want retired with its one rating", retired)
	}
	active, err := f.svc.ActiveAspects(ctx, ch)
	if err != nil || len(active) != 1 || active[0].Labels["en"] != "Packaging" {
		t.Errorf("the form's aspects = %+v, %v - want Packaging alone", active, err)
	}
	if n := f.count(`SELECT COUNT(*) FROM company_review_aspect_ratings WHERE aspect_id = $1`, delivery.ID); n != 1 {
		t.Errorf("%d ratings left on the retired aspect, want 1", n)
	}

	// Saved again as it is, it stays retired since the first time; taken back, it is asked again
	first := *retired.RetiredAt
	if saved, err = f.svc.SaveAspects(ctx, ch, asInput(saved)); err != nil {
		t.Fatal(err)
	}
	if again := byLabel(saved, "en")["Delivery"]; again.Active() || !again.RetiredAt.Equal(first) {
		t.Errorf("retired twice = %+v, want the first retirement kept", again)
	}
	set = asInput(saved)
	set[0].Retired = false
	if saved, err = f.svc.SaveAspects(ctx, ch, set); err != nil {
		t.Fatal(err)
	}
	if !byLabel(saved, "en")["Delivery"].Active() {
		t.Error("an aspect taken back from retirement is still retired")
	}
}

// 5.5: an aspect nobody rated is deleted by leaving it out; one with ratings is refused, whole save undone
func TestDeletingAnAspectIsRefusedOnceItIsRated(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch := f.channel()
	saved, err := f.svc.SaveAspects(ctx, ch, []AspectInput{
		{Labels: map[string]string{"en": "Delivery"}},
		{Labels: map[string]string{"en": "Packaging"}},
		{Labels: map[string]string{"en": "Support"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	all := byLabel(saved, "en")
	f.reviewRating(ch, map[uuid.UUID]int{all["Delivery"].ID: 5})

	// Leaving out the rated one is refused, and nothing else in that save happens either
	set := []AspectInput{
		{ID: all["Packaging"].ID, Labels: map[string]string{"en": "Boxes"}},
		{Labels: map[string]string{"en": "Price"}},
	}
	if _, err := f.svc.SaveAspects(ctx, ch, set); !errors.Is(err, ErrAspectInUse) {
		t.Fatalf("deleting a rated aspect: err = %v, want ErrAspectInUse", err)
	}
	after, _ := f.svc.Aspects(ctx, ch)
	if got := byLabel(after, "en"); len(after) != 3 || got["Packaging"].ID == uuid.Nil || got["Support"].ID == uuid.Nil {
		t.Fatalf("after the refused save = %+v, want the three aspects untouched", after)
	}

	// Leaving out one nobody rated removes it
	after, err = f.svc.SaveAspects(ctx, ch, []AspectInput{
		{ID: all["Delivery"].ID, Labels: map[string]string{"en": "Delivery"}},
		{ID: all["Packaging"].ID, Labels: map[string]string{"en": "Packaging"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 2 || f.count(`SELECT COUNT(*) FROM company_review_aspects WHERE id = $1`, all["Support"].ID) != 0 {
		t.Errorf("after leaving out Support = %+v, want it gone", after)
	}
}

// 5.6: ten at once, and retired ones don't count
func TestAChannelAsksAboutAtMostTenAspectsAtOnce(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch := f.channel()
	var set []AspectInput
	for i := range MaxActiveAspects {
		set = append(set, AspectInput{Labels: map[string]string{"en": fmt.Sprintf("Aspect %d", i+1)}})
	}
	saved, err := f.svc.SaveAspects(ctx, ch, set)
	if err != nil || len(saved) != MaxActiveAspects {
		t.Fatalf("saving %d aspects: %d saved, %v", MaxActiveAspects, len(saved), err)
	}
	eleven := append(asInput(saved), AspectInput{Labels: map[string]string{"en": "One too many"}})
	if _, err := f.svc.SaveAspects(ctx, ch, eleven); !errors.Is(err, ErrTooManyAspects) {
		t.Fatalf("an 11th active aspect: err = %v, want ErrTooManyAspects", err)
	}
	if got, _ := f.svc.Aspects(ctx, ch); len(got) != MaxActiveAspects {
		t.Errorf("after the refused save the channel has %d aspects, want %d", len(got), MaxActiveAspects)
	}
	eleven[0].Retired = true
	if saved, err = f.svc.SaveAspects(ctx, ch, eleven); err != nil || len(saved) != MaxActiveAspects+1 {
		t.Errorf("an 11th with one retired: %d saved, %v - want it taken", len(saved), err)
	}
}

// 5.1: a channel's aspects are its own - another channel's save neither sees nor changes them
func TestAnotherChannelsAspectsAreUntouched(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	here, elsewhere := f.channel(), f.channel()
	theirs, err := f.svc.SaveAspects(ctx, elsewhere, []AspectInput{{Labels: map[string]string{"en": "Delivery"}}})
	if err != nil {
		t.Fatal(err)
	}

	// Saving this channel's set, which doesn't name theirs, deletes nothing of theirs
	if _, err := f.svc.SaveAspects(ctx, here, []AspectInput{{Labels: map[string]string{"en": "Support"}}}); err != nil {
		t.Fatal(err)
	}
	// Naming theirs by id is refused, and changes nothing
	stolen := []AspectInput{{ID: theirs[0].ID, Labels: map[string]string{"en": "Hijacked"}, Retired: true}}
	if _, err := f.svc.SaveAspects(ctx, here, stolen); !errors.Is(err, ErrUnknownAspect) {
		t.Fatalf("saving another channel's aspect: err = %v, want ErrUnknownAspect", err)
	}
	if _, err := f.svc.SaveAspects(ctx, here, []AspectInput{}); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Aspects(ctx, elsewhere)
	if err != nil || len(got) != 1 || got[0].Labels["en"] != "Delivery" || !got[0].Active() {
		t.Errorf("the other channel's aspects = %+v, %v - want Delivery as it was", got, err)
	}
	if mine, _ := f.svc.Aspects(ctx, here); len(mine) != 0 {
		t.Errorf("this channel's aspects after an empty save = %+v, want none", mine)
	}
	// The same aspect named twice in one set is not two aspects
	twice := []AspectInput{
		{ID: theirs[0].ID, Labels: map[string]string{"en": "A"}},
		{ID: theirs[0].ID, Labels: map[string]string{"en": "B"}},
	}
	if _, err := f.svc.SaveAspects(ctx, elsewhere, twice); !errors.Is(err, ErrUnknownAspect) {
		t.Errorf("one aspect named twice: err = %v, want ErrUnknownAspect", err)
	}
}

type knownLocales map[string]bool

func (k knownLocales) EnsureExists(_ context.Context, code string) error {
	if !k[code] {
		return errors.New("no such locale: " + code)
	}
	return nil
}

// A label is stored under a locale the install has, asked about by its lowercase code
func TestALabelsLocaleMustExist(t *testing.T) {
	f := newFixture(t)
	f.svc.SetLocaleValidator(knownLocales{"en": true, "de": true})
	ctx := context.Background()
	ch := f.channel()
	if _, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"en": "Delivery", "xx": "?"}}}); err == nil {
		t.Error("a label in a locale the install doesn't have was stored")
	}
	if _, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"EN": "Delivery", "DE": "Lieferung"}}}); err != nil {
		t.Errorf("labels in known locales, uppercase: %v", err)
	}
}
