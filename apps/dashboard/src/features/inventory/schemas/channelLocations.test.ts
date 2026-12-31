import { describe, expect, it } from 'vitest'
import { channelLocationsDiff, channelLocationsSchema, toChannelLocationsValues, toLocationAssignments } from './channelLocations'

// What these pin: the list is read in priority order, written whole with priorities 0..n-1, and any change to it - a
// move deep in a long list included - is a change the page can save

const entry = (id: string, priority: number) => ({ priority, location: { id } })

describe('channel locations', () => {
  it('reads the list in priority order, whatever order the server sent it in', () => {
    expect(toChannelLocationsValues({ inventoryLocations: [entry('b', 5), entry('a', 0), entry('c', 9)] })).toEqual({
      locationIds: ['a', 'b', 'c'],
    })
  })

  it('writes the whole list with priorities counted from zero', () => {
    expect(toLocationAssignments({ locationIds: ['c', 'a'] })).toEqual([
      { locationId: 'c', priority: 0 },
      { locationId: 'a', priority: 1 },
    ])
    expect(toLocationAssignments({ locationIds: [] })).toEqual([])
  })

  it('refuses the same location twice', () => {
    expect(channelLocationsSchema.safeParse({ locationIds: ['a', 'a'] }).success).toBe(false)
    expect(channelLocationsSchema.safeParse({ locationIds: ['a', 'b'] }).success).toBe(true)
  })

  it('shows the ordered list before and after, and nothing when it is the same list', () => {
    const diff = channelLocationsDiff((id) => ({ a: 'Main', b: 'Outlet' })[id] ?? id)
    expect(diff({ locationIds: ['a', 'b'] }, { locationIds: ['a', 'b'] })).toEqual([])
    expect(diff({ locationIds: ['a', 'b'] }, { locationIds: ['b', 'a'] })).toEqual([
      { kind: 'change', label: 'Locations in order', before: '1. Main, 2. Outlet', after: '1. Outlet, 2. Main' },
    ])
    expect(diff({ locationIds: ['a'] }, { locationIds: [] })).toEqual([
      { kind: 'change', label: 'Locations in order', before: '1. Main', after: 'None' },
    ])
  })

  it('still sees a move at the end of a long list', () => {
    const ids = Array.from({ length: 40 }, (_, i) => `location-${i}`)
    const moved = [...ids.slice(0, 38), ids[39], ids[38]]
    expect(channelLocationsDiff((id) => id)({ locationIds: ids }, { locationIds: moved })).toHaveLength(1)
  })
})
