import { z } from 'zod'
import type { InventoryTransferStatus } from '@/graphql/schema.types'
import type { SectionDiffEntry } from '@/shared/saving/saveRegistry'
import { added, changed, removed } from '@/shared/saving/diff'
import { numberText, parseNumberText } from '@/shared/schemas/fields'

// Stock transfer form - THE field list. Values, validation, the mutation inputs and the confirm-dialog diff all come
// from here (see docs/conventions.md, "Record forms")

type Place = { id: string; name: string; isActive: boolean }

// What the transfer query returns, as far as the form cares
export type ExistingTransfer = {
  id: string
  number: string
  status: InventoryTransferStatus
  note: string
  source: Place
  destination: Place
  lines: {
    id: string
    // Null once the product is deleted - the line stays, under the SKU it had
    productId?: string | null
    productName?: string | null
    sku: string
    quantity: number
  }[]
}

const lineSchema = z
  .object({
    productId: z.string().min(1).describe('The product this line moves'),
    sku: z.string().describe("The product's SKU, shown on the line - not sent"),
    name: z.string().describe("The product's name, shown on the line - empty string when it has none; not sent"),
    // Text while it is typed, a number on the way out
    quantity: numberText({ above: 0 }, 'More than zero').describe('How many units to move, written as text - more than zero'),
  })
  .describe('One line of a transfer: a product and how many of it')

export const transferSchema = z
  .object({
    sourceLocationId: z.string().min(1, 'Pick the location the stock leaves').describe('Id of the location the stock leaves'),
    destinationLocationId: z.string().min(1, 'Pick the location the stock goes to').describe('Id of the location the stock goes to - not the source'),
    note: z.string().describe('Free text about the transfer - empty string for none'),
    lines: z.array(lineSchema).describe('The products to move, each once'),
  })
  .superRefine((v, ctx) => {
    if (v.sourceLocationId !== '' && v.sourceLocationId === v.destinationLocationId) {
      ctx.addIssue({ code: 'custom', path: ['destinationLocationId'], message: 'Pick a different location from the one the stock leaves' })
    }
    const seen = new Set<string>()
    for (const line of v.lines) {
      if (seen.has(line.productId)) {
        ctx.addIssue({ code: 'custom', path: ['lines'], message: `${line.sku} is on the transfer twice - a product goes on one line` })
        break
      }
      seen.add(line.productId)
    }
  })
  .describe('A stock transfer: products moved from one inventory location to another')

export type TransferValues = z.infer<typeof transferSchema>
export type TransferLineValues = TransferValues['lines'][number]

export const TRANSFER_LABELS: Record<string, string> = {
  sourceLocationId: 'From',
  destinationLocationId: 'To',
  note: 'Note',
  lines: 'Lines',
}

// A line whose product was deleted has nothing to edit and nothing to send, so it stays out of the form - the page
// shows it from the record
export function toTransferValues(transfer?: ExistingTransfer | null): TransferValues {
  return {
    sourceLocationId: transfer?.source.id ?? '',
    destinationLocationId: transfer?.destination.id ?? '',
    note: transfer?.note ?? '',
    lines: (transfer?.lines ?? []).flatMap((line) =>
      line.productId ? [{ productId: line.productId, sku: line.sku, name: line.productName ?? '', quantity: String(line.quantity) }] : [],
    ),
  }
}

const lineInputs = (lines: TransferLineValues[]) => lines.map((l) => ({ productId: l.productId, quantity: parseNumberText(l.quantity) ?? 0 }))

export function toTransferCreateInput(v: TransferValues) {
  return {
    sourceLocationId: v.sourceLocationId,
    destinationLocationId: v.destinationLocationId,
    note: v.note.trim(),
    lines: lineInputs(v.lines),
  }
}

// Same products, in the same order, in the same quantities - "3" and "3.0" are the same quantity
function sameLines(a: TransferLineValues[], b: TransferLineValues[]): boolean {
  return a.length === b.length && a.every((l, i) => l.productId === b[i].productId && parseNumberText(l.quantity) === parseNumberText(b[i].quantity))
}

// Only what changed goes out. The server keeps a field that is left out, and `lines` replaces the whole set - sending
// it untouched would drop a line whose product was deleted. A transfer in transit takes its note and nothing else
export function toTransferUpdateInput(id: string, status: InventoryTransferStatus, baseline: TransferValues, v: TransferValues) {
  const note = v.note.trim() !== baseline.note.trim() ? { note: v.note.trim() } : {}
  if (status !== 'DRAFT') return { id, ...note }
  return {
    id,
    ...(v.sourceLocationId !== baseline.sourceLocationId ? { sourceLocationId: v.sourceLocationId } : {}),
    ...(v.destinationLocationId !== baseline.destinationLocationId ? { destinationLocationId: v.destinationLocationId } : {}),
    ...note,
    ...(sameLines(baseline.lines, v.lines) ? {} : { lines: lineInputs(v.lines) }),
  }
}

const quantityText = (v: string) => String(parseNumberText(v) ?? v.trim())
const lineSummary = (l: TransferLineValues) => `${quantityText(l.quantity)} × ${l.name || l.sku}`

// The form holds location ids; the dialog shows names, so the page hands in how to name one
export function transferDiff(locationName: (id: string) => string) {
  return (original: TransferValues, values: TransferValues): SectionDiffEntry[] => {
    const out: SectionDiffEntry[] = []
    const push = (entry: SectionDiffEntry | null) => {
      if (entry) out.push(entry)
    }
    push(changed(TRANSFER_LABELS.sourceLocationId, locationName(original.sourceLocationId), locationName(values.sourceLocationId)))
    push(changed(TRANSFER_LABELS.destinationLocationId, locationName(original.destinationLocationId), locationName(values.destinationLocationId)))
    push(changed(TRANSFER_LABELS.note, original.note, values.note))

    const before = new Map(original.lines.map((l) => [l.productId, l]))
    const after = new Map(values.lines.map((l) => [l.productId, l]))
    for (const line of original.lines) {
      const now = after.get(line.productId)
      if (!now) out.push(removed(`Line · ${line.sku}`, lineSummary(line)))
      else push(changed(`Line · ${line.sku} · quantity`, quantityText(line.quantity), quantityText(now.quantity)))
    }
    for (const line of values.lines) {
      if (!before.has(line.productId)) out.push(added(`Line · ${line.sku}`, lineSummary(line)))
    }
    return out
  }
}
