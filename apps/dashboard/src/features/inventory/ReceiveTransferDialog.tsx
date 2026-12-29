import { useMutation, useQuery } from '@apollo/client/react'
import { FieldError } from '@/components/form/fields'
import { FormDialogBody } from '@/components/form/FormDialogBody'
import { useDialogForm } from '@/components/form/useDialogForm'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { InventoryAdjustmentReasonsDocument, ReceiveInventoryTransferDocument } from './Inventory.gql'
import { receiptSchema, shortBy, toReceiptInput, toReceiptValues } from './schemas/transfer-receipt'

// Radix has no empty-string item, so "no reason" needs a value of its own
const NO_REASON = '__none__'

type Receivable = {
  id: string
  number: string
  destination: { name: string }
  lines: { id: string; productId?: string | null; productName?: string | null; sku: string; quantity: number }[]
}

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  transfer: Receivable
}

// Receiving is a lifecycle step, not a field edit: the dialog has its own submit, and what it writes can't be taken back
export function ReceiveTransferDialog({ open, onOpenChange, transfer }: Props) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-2xl">
        <ReceiveTransferForm transfer={transfer} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  )
}

// Lives inside DialogContent, so each open starts from every line arrived in full
function ReceiveTransferForm({ transfer, onClose }: { transfer: Receivable; onClose: () => void }) {
  const [receive] = useMutation(ReceiveInventoryTransferDocument)
  // The active reasons only - what a new shortfall may name
  const reasons = useQuery(InventoryAdjustmentReasonsDocument).data?.inventoryAdjustmentReasons ?? []
  const dialog = useDialogForm({
    baseline: toReceiptValues(transfer.lines),
    schema: receiptSchema,
    submit: async (value) => {
      await receive({ variables: { input: toReceiptInput(transfer.id, value) } })
    },
    onSaved: onClose,
  })
  const { form } = dialog
  const orphaned = transfer.lines.filter((l) => !l.productId)

  return (
    <FormDialogBody
      dialog={dialog}
      title={`Receive ${transfer.number}`}
      description={`Say what arrived at ${transfer.destination.name}. That much is added to its stock; anything short is recorded on the line and added nowhere. A transfer is received once.`}
      submitLabel="Receive transfer"
      onCancel={onClose}
      scrollable
    >
      <form.Field name="lines" mode="array">
        {(lines) => (
          <div className="grid gap-2">
            {/* An array field re-renders when a line comes or goes, not when one is typed in - so only what is fixed
                (SKU, name, shipped) is read here, and the part that follows the typed quantity subscribes to it */}
            {lines.state.value.map((line, i) => (
              <div key={line.lineId} className="grid gap-2 rounded-md border p-3">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="grid gap-0.5">
                    <code className="font-mono text-xs">{line.sku}</code>
                    {line.name && <span className="text-sm">{line.name}</span>}
                  </div>
                  <form.Field name={`lines[${i}].received`}>
                    {(f) => (
                      <div className="grid justify-items-end gap-1">
                        <div className="flex items-center gap-2">
                          <Input
                            type="number"
                            min={0}
                            max={line.shipped}
                            step="any"
                            inputMode="decimal"
                            aria-label={`Received of ${line.sku}`}
                            aria-invalid={f.state.meta.errors.length > 0 ? true : undefined}
                            value={f.state.value}
                            onChange={(e) => f.handleChange(e.target.value)}
                            onBlur={f.handleBlur}
                            className="h-8 w-24"
                          />
                          <span className="text-xs whitespace-nowrap text-muted-foreground">of {line.shipped} shipped</span>
                        </div>
                        <FieldError field={f} />
                      </div>
                    )}
                  </form.Field>
                </div>
                <form.Subscribe selector={(state) => shortBy({ ...line, received: state.values.lines[i]?.received ?? '' })}>
                  {(short) =>
                    short > 0 ? (
                      <div className="flex flex-wrap items-center gap-2 border-t pt-2">
                        <span className="text-xs font-medium text-warning">{short} short</span>
                        <form.Field name={`lines[${i}].reasonCode`}>
                          {(f) => (
                            <Select value={f.state.value || NO_REASON} onValueChange={(v) => f.handleChange(v === NO_REASON ? '' : v)}>
                              <SelectTrigger aria-label={`Why ${line.sku} is short`} className="h-8 w-56">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value={NO_REASON}>No reason</SelectItem>
                                {reasons.map((r) => (
                                  <SelectItem key={r.code} value={r.code}>
                                    {r.name}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          )}
                        </form.Field>
                        <form.Field name={`lines[${i}].note`}>
                          {(f) => (
                            <Input
                              aria-label={`Note on ${line.sku}`}
                              value={f.state.value}
                              onChange={(e) => f.handleChange(e.target.value)}
                              placeholder="Note (optional)"
                              className="h-8 min-w-40 flex-1"
                            />
                          )}
                        </form.Field>
                      </div>
                    ) : null
                  }
                </form.Subscribe>
              </div>
            ))}
            {orphaned.map((line) => (
              <div key={line.id} className="grid gap-0.5 rounded-md border border-dashed p-3">
                <code className="font-mono text-xs">{line.sku}</code>
                <span className="text-sm text-muted-foreground">Product deleted. Nothing is added for this line.</span>
              </div>
            ))}
          </div>
        )}
      </form.Field>
    </FormDialogBody>
  )
}
