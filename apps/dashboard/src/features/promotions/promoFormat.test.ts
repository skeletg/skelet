import { describe, expect, it } from 'vitest'
import { formatAmounts, formatCents, soleCurrency } from './promoFormat'
import { summariseType } from './typeCategory'

// What these pin: promotion money is never shown as a sum across currencies. A figure in one currency reads as money in
// it, one in several reads as a figure each, and an amount whose currency nothing says stays a plain number - never a
// guessed "$"

describe('promotion money', () => {
  it('formats a figure in one currency as money in it', () => {
    expect(formatAmounts([{ currency: 'USD', cents: 123450 }])).toMatch(/^\$1[,.]?234[.,]50$/)
    expect(formatAmounts([{ currency: 'JPY', cents: 1500 }])).toMatch(/1[,.]?500/)
    expect(formatAmounts([{ currency: 'JPY', cents: 1500 }])).not.toMatch(/15[.,]00/)
  })

  it('shows one figure per currency, and no sum', () => {
    const text = formatAmounts([
      { currency: 'EUR', cents: 4003 },
      { currency: 'USD', cents: 120 },
    ])
    expect(text).toMatch(/€\s?40[.,]03|40[.,]03\s?€/)
    expect(text).toMatch(/\$1[.,]20/)
    expect(text).toContain(' · ')
    expect(text).not.toMatch(/41[.,]23/)
  })

  it('reads nothing as zero in the currency in view, and as a plain 0 when there is none', () => {
    expect(formatAmounts([], 'EUR')).toMatch(/€\s?0[.,]00|0[.,]00\s?€/)
    expect(formatAmounts([])).toBe('0')
  })

  it('names the currency a set of figures is in, when it is one', () => {
    expect(soleCurrency([[{ currency: 'EUR', cents: 1 }], [{ currency: 'EUR', cents: 2 }], []])).toBe('EUR')
    expect(soleCurrency([[{ currency: 'EUR', cents: 1 }], [{ currency: 'USD', cents: 2 }]])).toBeNull()
    expect(soleCurrency([[], []])).toBeNull()
  })

  it('formats an amount without a currency as a plain number', () => {
    expect(formatCents(123450)).toMatch(/^1[,.]?234[.,]50$/)
  })

  it('summarises a rule’s amounts in its channel’s currency, and without "$" when it has no channel', () => {
    expect(summariseType('core.fixed_off_subtotal', 'Fixed off', { cents: 1000 })).toMatch(/^10[.,]00 off cart$/)
    expect(summariseType('core.cart_subtotal_range', 'Subtotal', { min_cents: 5000, max_cents: 10000 })).not.toContain('$')
    expect(summariseType('core.fixed_off_subtotal', 'Fixed off', { cents: 1000 }, 'USD')).toMatch(/^\$10[.,]00 off cart$/)
    expect(summariseType('core.fixed_off_subtotal', 'Fixed off', { cents: 1000 }, 'JPY')).toMatch(/1[,.]?000 off cart$/)
  })
})
