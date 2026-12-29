import { z } from 'zod'
import { parseNumberText } from '@/shared/schemas/fields'

// The receipt dialog of a transfer in transit: what arrived of each line, and why any of it did not

type ShippedLine = { id: string; productId?: string | null; productName?: string | null; sku: string; quantity: number }

const receiptLineSchema = z
  .object({
    lineId: z.string().describe('The transfer line this is the receipt of'),
    sku: z.string().describe("The line's SKU, shown in the dialog - not sent"),
    name: z.string().describe("The product's name, shown in the dialog - not sent"),
    shipped: z.number().describe('How many were shipped - the most that can have arrived'),
    received: z.string().describe('How many arrived, written as text - from zero to the quantity shipped'),
    reasonCode: z.string().describe('Code of the adjustment reason for a shortfall - empty string for none, and only read when fewer arrived than shipped'),
    note: z.string().describe('Free text about a shortfall - empty string for none, and only read when fewer arrived than shipped'),
  })
  .superRefine((line, ctx) => {
    const received = parseNumberText(line.received)
    if (received === null || received < 0 || received > line.shipped) {
      ctx.addIssue({ code: 'custom', path: ['received'], message: `From 0 to ${line.shipped}` })
    }
  })
  .describe("One line's receipt")

export const receiptSchema = z.object({ lines: z.array(receiptLineSchema).describe('One receipt per line that still has its product') }).describe('The receipt of a stock transfer')

export type ReceiptValues = z.infer<typeof receiptSchema>
export type ReceiptLineValues = ReceiptValues['lines'][number]

// Every line starts as arrived in full - the usual case is one click. A line whose product was deleted has nothing to
// receive: the server moves no stock for it, so it is not asked about
export function toReceiptValues(lines: ShippedLine[]): ReceiptValues {
  return {
    lines: lines.flatMap((line) =>
      line.productId
        ? [{ lineId: line.id, sku: line.sku, name: line.productName ?? '', shipped: line.quantity, received: String(line.quantity), reasonCode: '', note: '' }]
        : [],
    ),
  }
}

// How many of the line did not arrive - 0 while the box is empty or says something that is not a quantity
export function shortBy(line: ReceiptLineValues): number {
  const received = parseNumberText(line.received)
  if (received === null || received < 0 || received >= line.shipped) return 0
  // To the ledger's four decimals, so 3 - 2.9 reads 0.1
  return Math.round((line.shipped - received) * 10000) / 10000
}

// A reason and a note go out only with a shortfall - the server refuses them on a line that arrived in full
export function toReceiptInput(id: string, v: ReceiptValues) {
  return {
    id,
    lines: v.lines.map((line) => {
      const short = shortBy(line) > 0
      const note = line.note.trim()
      return {
        lineId: line.lineId,
        receivedQuantity: parseNumberText(line.received) ?? 0,
        ...(short && line.reasonCode ? { shortfallReasonCode: line.reasonCode } : {}),
        ...(short && note ? { shortfallNote: note } : {}),
      }
    }),
  }
}
