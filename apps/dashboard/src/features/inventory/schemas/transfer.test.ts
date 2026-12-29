import { describe, expect, it } from 'vitest'
import {
  toTransferCreateInput,
  toTransferUpdateInput,
  toTransferValues,
  transferDiff,
  transferSchema,
  type ExistingTransfer,
  type TransferValues,
} from './transfer'

const issuesOf = (values: unknown) => transferSchema.safeParse(values).error?.issues.map((i) => `${i.path.join('.')}: ${i.message}`) ?? []

const stored: ExistingTransfer = {
  id: 't1',
  number: 'TR-000007',
  status: 'DRAFT',
  note: 'Opening stock',
  source: { id: 'loc-1', name: 'Central warehouse', isActive: true },
  destination: { id: 'loc-2', name: 'High street shop', isActive: true },
  lines: [
    { id: 'l1', productId: 'p1', productName: 'Blue tee', sku: 'TEE-BLUE', quantity: 3 },
    { id: 'l2', productId: 'p2', productName: null, sku: 'MUG', quantity: 1.5 },
    { id: 'l3', productId: null, productName: null, sku: 'GONE', quantity: 4 },
  ],
}

const names: Record<string, string> = { 'loc-1': 'Central warehouse', 'loc-2': 'High street shop', 'loc-3': 'Outlet' }
const diff = transferDiff((id) => names[id] ?? '')

describe('transfer values', () => {
  it('starts a new transfer empty', () => {
    expect(toTransferValues()).toEqual({ sourceLocationId: '', destinationLocationId: '', note: '', lines: [] })
  })

  it('reads a stored transfer, leaving out a line whose product is gone', () => {
    expect(toTransferValues(stored)).toEqual({
      sourceLocationId: 'loc-1',
      destinationLocationId: 'loc-2',
      note: 'Opening stock',
      lines: [
        { productId: 'p1', sku: 'TEE-BLUE', name: 'Blue tee', quantity: '3' },
        { productId: 'p2', sku: 'MUG', name: '', quantity: '1.5' },
      ],
    })
  })
})

describe('transfer schema', () => {
  const base = toTransferValues(stored)

  it('accepts a draft with no lines yet', () => {
    expect(issuesOf({ ...base, lines: [] })).toEqual([])
  })

  it('wants both locations, and two different ones', () => {
    expect(issuesOf({ ...base, sourceLocationId: '', destinationLocationId: '' })).toEqual([
      'sourceLocationId: Pick the location the stock leaves',
      'destinationLocationId: Pick the location the stock goes to',
    ])
    expect(issuesOf({ ...base, destinationLocationId: 'loc-1' })).toEqual([
      'destinationLocationId: Pick a different location from the one the stock leaves',
    ])
  })

  it('refuses a quantity that is not more than zero', () => {
    for (const quantity of ['0', '-2', '', 'three']) {
      expect(issuesOf({ ...base, lines: [{ ...base.lines[0], quantity }] })).toEqual(['lines.0.quantity: More than zero'])
    }
    expect(issuesOf({ ...base, lines: [{ ...base.lines[0], quantity: '0.25' }] })).toEqual([])
  })

  it('refuses the same product on two lines', () => {
    expect(issuesOf({ ...base, lines: [base.lines[0], base.lines[0]] })).toEqual([
      'lines: TEE-BLUE is on the transfer twice - a product goes on one line',
    ])
  })
})

describe('transfer inputs', () => {
  const base = toTransferValues(stored)

  it('creates with the note trimmed and the quantities as numbers', () => {
    expect(toTransferCreateInput({ ...base, note: '  for the opening  ' })).toEqual({
      sourceLocationId: 'loc-1',
      destinationLocationId: 'loc-2',
      note: 'for the opening',
      lines: [
        { productId: 'p1', quantity: 3 },
        { productId: 'p2', quantity: 1.5 },
      ],
    })
  })

  it('updates with only what changed', () => {
    expect(toTransferUpdateInput('t1', 'DRAFT', base, base)).toEqual({ id: 't1' })
    expect(toTransferUpdateInput('t1', 'DRAFT', base, { ...base, note: 'Second delivery', destinationLocationId: 'loc-3' })).toEqual({
      id: 't1',
      destinationLocationId: 'loc-3',
      note: 'Second delivery',
    })
  })

  it('sends every line once any line changed, and none when the quantity only reads differently', () => {
    const edited: TransferValues = { ...base, lines: [{ ...base.lines[0], quantity: '5' }, base.lines[1]] }
    expect(toTransferUpdateInput('t1', 'DRAFT', base, edited)).toEqual({
      id: 't1',
      lines: [
        { productId: 'p1', quantity: 5 },
        { productId: 'p2', quantity: 1.5 },
      ],
    })
    const sameNumber: TransferValues = { ...base, lines: [{ ...base.lines[0], quantity: '3.0' }, base.lines[1]] }
    expect(toTransferUpdateInput('t1', 'DRAFT', base, sameNumber)).toEqual({ id: 't1' })
  })

  it('sends a transfer in transit its note and nothing else', () => {
    const edited: TransferValues = { ...base, sourceLocationId: 'loc-3', note: 'Left on the 14:00 truck', lines: [] }
    expect(toTransferUpdateInput('t1', 'IN_TRANSIT', base, edited)).toEqual({ id: 't1', note: 'Left on the 14:00 truck' })
  })
})

describe('transfer diff', () => {
  const base = toTransferValues(stored)

  it('is empty for an untouched form, and for a quantity that only reads differently', () => {
    expect(diff(base, base)).toEqual([])
    expect(diff(base, { ...base, note: ' Opening stock ', lines: [{ ...base.lines[0], quantity: '3.0' }, base.lines[1]] })).toEqual([])
  })

  it('names the locations, and lists each line added, removed or changed', () => {
    const edited: TransferValues = {
      sourceLocationId: 'loc-1',
      destinationLocationId: 'loc-3',
      note: 'Second delivery',
      lines: [
        { ...base.lines[0], quantity: '5' },
        { productId: 'p9', sku: 'CAP', name: 'Cap', quantity: '2' },
      ],
    }
    expect(diff(base, edited)).toEqual([
      { kind: 'change', label: 'To', before: 'High street shop', after: 'Outlet' },
      { kind: 'change', label: 'Note', before: 'Opening stock', after: 'Second delivery' },
      { kind: 'change', label: 'Line · TEE-BLUE · quantity', before: '3', after: '5' },
      { kind: 'remove', label: 'Line · MUG', before: '1.5 × MUG', after: '' },
      { kind: 'add', label: 'Line · CAP', before: '', after: '2 × Cap' },
    ])
  })
})
