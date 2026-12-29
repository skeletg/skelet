import { z } from 'zod'
import { handleSlug, wholeNumber } from '@/shared/schemas/fields'

// The adjustment reason dialog - one entry of the list an admin picks from when they change stock by hand

export type ExistingReason = {
  id: string
  code: string
  name: string
  isActive: boolean
  sortOrder: number
}

export const reasonSchema = z
  .object({
    // What an integration or an import sends - the server's rule (slug.ValidateIdentifier), fixed once created
    code: handleSlug().describe('Stable code of the reason, such as damaged - set on create, never changed'),
    name: z.string().trim().min(1, 'Name is required').describe('What the reason is called wherever it is shown'),
    sortOrder: wholeNumber().describe('Position in the list and in pickers - lower first'),
    isActive: z.boolean().describe('Whether the reason can be picked for a new stock change'),
  })
  .describe('An adjustment reason: why stock was changed by hand')

export type ReasonValues = z.infer<typeof reasonSchema>

export function toReasonValues(reason?: ExistingReason | null): ReasonValues {
  return {
    code: reason?.code ?? '',
    name: reason?.name ?? '',
    sortOrder: reason?.sortOrder ?? 0,
    isActive: reason?.isActive ?? true,
  }
}

export function toReasonCreateInput(v: ReasonValues) {
  return { code: v.code.trim(), name: v.name.trim(), sortOrder: v.sortOrder, isActive: v.isActive }
}

// No code: the server has no field for it on an update
export function toReasonUpdateInput(id: string, v: ReasonValues) {
  return { id, name: v.name.trim(), sortOrder: v.sortOrder, isActive: v.isActive }
}
