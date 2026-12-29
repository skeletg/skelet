import { describe, expect, it } from 'vitest'
import { receiptSchema, shortBy, toReceiptInput, toReceiptValues } from './transfer-receipt'

const shipped = [
  { id: 'l1', productId: 'p1', productName: 'Blue tee', sku: 'TEE-BLUE', quantity: 3 },
  { id: 'l2', productId: 'p2', productName: null, sku: 'MUG', quantity: 2.5 },
  { id: 'l3', productId: null, productName: null, sku: 'GONE', quantity: 4 },
]

const issuesOf = (values: unknown) => receiptSchema.safeParse(values).error?.issues.map((i) => `${i.path.join('.')}: ${i.message}`) ?? []

describe('transfer receipt', () => {
  it('starts with every line arrived in full, and asks nothing about a deleted product', () => {
    expect(toReceiptValues(shipped)).toEqual({
      lines: [
        { lineId: 'l1', sku: 'TEE-BLUE', name: 'Blue tee', shipped: 3, received: '3', reasonCode: '', note: '' },
        { lineId: 'l2', sku: 'MUG', name: '', shipped: 2.5, received: '2.5', reasonCode: '', note: '' },
      ],
    })
  })

  it('holds a received quantity between zero and what was shipped', () => {
    const base = toReceiptValues(shipped)
    expect(issuesOf(base)).toEqual([])
    expect(issuesOf({ lines: [{ ...base.lines[0], received: '0' }] })).toEqual([])
    for (const received of ['4', '-1', '', 'two']) {
      expect(issuesOf({ lines: [{ ...base.lines[0], received }] })).toEqual(['lines.0.received: From 0 to 3'])
    }
  })

  it('knows how much is short', () => {
    const [tee, mug] = toReceiptValues(shipped).lines
    expect(shortBy(tee)).toBe(0)
    expect(shortBy({ ...tee, received: '1' })).toBe(2)
    expect(shortBy({ ...mug, received: '2.4' })).toBe(0.1)
    // Not a quantity yet: nothing to explain
    expect(shortBy({ ...tee, received: '' })).toBe(0)
    expect(shortBy({ ...tee, received: '9' })).toBe(0)
  })

  it('sends every line, with a reason and a note only where less arrived', () => {
    const [tee, mug] = toReceiptValues(shipped).lines
    expect(
      toReceiptInput('t1', {
        lines: [
          // A reason left on a line that was typed back to full is not sent
          { ...tee, reasonCode: 'damaged', note: 'never mind' },
          { ...mug, received: '1', reasonCode: 'lost', note: '  one box missing  ' },
        ],
      }),
    ).toEqual({
      id: 't1',
      lines: [
        { lineId: 'l1', receivedQuantity: 3 },
        { lineId: 'l2', receivedQuantity: 1, shortfallReasonCode: 'lost', shortfallNote: 'one box missing' },
      ],
    })
    expect(toReceiptInput('t1', { lines: [{ ...tee, received: '2' }] })).toEqual({ id: 't1', lines: [{ lineId: 'l1', receivedQuantity: 2 }] })
  })
})
