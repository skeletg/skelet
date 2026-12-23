package tax

import "sort"

// Ledger collects tax amounts produced by effects during one Engine.Evaluate
type Ledger struct {
	entries []LedgerEntry
}

type LedgerEntry struct {
	Cents   int64
	RateBPS int32
	// The tax-inclusive price this entry's rate is taken out of, 0 for an amount added outright
	inclusiveOf int64
}

func (l *Ledger) Add(cents int64, rateBPS int32) {
	if cents == 0 {
		return
	}
	l.entries = append(l.entries, LedgerEntry{Cents: cents, RateBPS: rateBPS})
}

// AddInclusive takes a rate's tax out of a price that already contains it. Every rate in the price is in it at once - gross = net x (1 + r1 + r2) -
// so one rate can't be extracted without knowing the others: gross x r1 / (1 + r1) treats r1 as the only tax in the price and takes more than
// is there. Each call therefore settles every rate on that price again, the tax being gross x sum / (1 + sum), shared between them by rate. A
// share is not final until the last effect has run, which is why the engine reads the ledger once all rules have applied
func (l *Ledger) AddInclusive(grossCents int64, rateBPS int32) {
	if grossCents <= 0 || rateBPS <= 0 {
		return
	}
	l.entries = append(l.entries, LedgerEntry{RateBPS: rateBPS, inclusiveOf: grossCents})
	l.settleInclusive(grossCents)
}

func (l *Ledger) settleInclusive(grossCents int64) {
	var at []int
	var sumBPS int64
	for i, e := range l.entries {
		if e.inclusiveOf == grossCents {
			at = append(at, i)
			sumBPS += int64(e.RateBPS)
		}
	}
	total := divRoundHalfUp(grossCents*sumBPS, 10000+sumBPS)
	// Whole cents by rate, then the cents rounding left over to the largest remainders - earlier entries first on a tie, so the split is the same every time
	remainders := make([]int64, len(at))
	left := total
	for n, i := range at {
		share := total * int64(l.entries[i].RateBPS)
		l.entries[i].Cents = share / sumBPS
		remainders[n] = share % sumBPS
		left -= l.entries[i].Cents
	}
	order := make([]int, len(at))
	for n := range order {
		order[n] = n
	}
	sort.SliceStable(order, func(a, b int) bool { return remainders[order[a]] > remainders[order[b]] })
	for _, n := range order {
		if left <= 0 {
			break
		}
		l.entries[at[n]].Cents++
		left--
	}
}

func divRoundHalfUp(n, d int64) int64 {
	if d == 0 {
		return 0
	}
	return (n + d/2) / d
}

// The running tax sum - the base for compound effects
func (l *Ledger) Total() int64 {
	var t int64
	for _, e := range l.entries {
		t += e.Cents
	}
	return t
}

func (l *Ledger) mark() int { return len(l.entries) }

func (l *Ledger) between(from, to int) []LedgerEntry {
	if from < 0 || to > len(l.entries) || from > to {
		return nil
	}
	return l.entries[from:to]
}
