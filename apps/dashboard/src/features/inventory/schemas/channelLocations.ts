import { z } from 'zod'
import type { SectionDiffEntry } from '@/shared/saving/saveRegistry'

// A channel's inventory locations on the Settings page - THE field list (docs/conventions.md, "Record forms"): the
// locations the channel sells from, in the order an order is allocated from them

export const channelLocationsSchema = z
  .object({
    locationIds: z
      .array(z.string())
      .describe('Ids of the locations the channel sells from, in allocation order - the first is drawn down first'),
  })
  .describe('The locations a channel sells from, in allocation order')
  .refine((v) => new Set(v.locationIds).size === v.locationIds.length, {
    message: 'A location can be assigned to a channel only once',
    path: ['locationIds'],
  })

export type ChannelLocationsValues = z.infer<typeof channelLocationsSchema>

export function toChannelLocationsValues(channel: {
  inventoryLocations: { priority: number; location: { id: string } }[]
}): ChannelLocationsValues {
  return { locationIds: [...channel.inventoryLocations].sort((a, b) => a.priority - b.priority).map((entry) => entry.location.id) }
}

// What setChannelLocations is sent: the whole list, priorities 0..n-1 in list order, so moves never leave gaps
export function toLocationAssignments(values: ChannelLocationsValues): { locationId: string; priority: number }[] {
  return values.locationIds.map((locationId, priority) => ({ locationId, priority }))
}

// One row: the whole ordered list before and after. The save replaces the list, so the admin reads the list - one that
// came out shorter than they meant is plain to see. Built here rather than with changed(), which clips at 120
// characters: a move near the end of a long list would compare equal, and the page would have nothing to save
export function channelLocationsDiff(nameOf: (id: string) => string) {
  const list = (ids: string[]) => (ids.length === 0 ? 'None' : ids.map((id, i) => `${i + 1}. ${nameOf(id)}`).join(', '))
  return (original: ChannelLocationsValues, draft: ChannelLocationsValues): SectionDiffEntry[] => {
    const same =
      original.locationIds.length === draft.locationIds.length && original.locationIds.every((id, i) => id === draft.locationIds[i])
    if (same) return []
    return [{ kind: 'change', label: 'Locations in order', before: list(original.locationIds), after: list(draft.locationIds) }]
  }
}
