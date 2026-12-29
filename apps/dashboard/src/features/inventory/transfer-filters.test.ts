import { describe, expect, it } from 'vitest'
import { transferFiltersForQuery } from './transfer-filters'

describe('transfer table server filters', () => {
  it('sends the statuses and both location lists', () => {
    expect(
      transferFiltersForQuery([
        { id: 'status', value: ['IN_TRANSIT', 'RECEIVED'] },
        { id: 'source', value: ['loc-1'] },
        { id: 'destination', value: ['loc-2', 'loc-3'] },
      ]),
    ).toEqual({ statuses: ['IN_TRANSIT', 'RECEIVED'], sourceLocationIds: ['loc-1'], destinationLocationIds: ['loc-2', 'loc-3'] })
  })

  it('filters nothing when nothing is picked', () => {
    expect(transferFiltersForQuery([])).toEqual({ statuses: [], sourceLocationIds: [], destinationLocationIds: [] })
  })

  it('ignores malformed URL filter values', () => {
    expect(
      transferFiltersForQuery([
        { id: 'status', value: ['SHIPPED', 'DRAFT', 7] },
        { id: 'source', value: 'loc-1' },
        { id: 'destination', value: [null, '', 'loc-2'] },
      ]),
    ).toEqual({ statuses: ['DRAFT'], sourceLocationIds: [], destinationLocationIds: ['loc-2'] })
  })
})
