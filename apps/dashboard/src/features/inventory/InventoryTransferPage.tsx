import { useCallback, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useMutation, useQuery } from '@apollo/client/react'
import { PlusIcon, Trash2Icon } from 'lucide-react'
import { DetailPageSection } from '@/components/layout/detail-page'
import { FieldError } from '@/components/form/fields'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { formatDateTime } from '@/lib/format'
import { usePermissions } from '@/shared/auth/usePermissions'
import { LoadError } from '@/shared/errors/LoadError'
import { ConfirmDialog } from '@/shared/dialogs/ConfirmDialog'
import { ClashNote } from '@/shared/saving/RestoredDraftBanner'
import { RecordFormPage } from '@/shared/saving/RecordFormPage'
import { useRecordForm } from '@/shared/saving/useRecordForm'
import { ProductPickerDialog } from '@/features/catalog/ProductPickerDialog'
import type { InventoryTransferAction } from '@/graphql/schema.types'
import { FlatModeDormancyBanner } from './FlatModeDormancyBanner'
import {
  CancelInventoryTransferDocument,
  CreateInventoryTransferDocument,
  InventoryLocationOptionsDocument,
  InventoryModeDocument,
  InventoryTransferDocument,
  ShipInventoryTransferDocument,
  UpdateInventoryTransferDocument,
  type InventoryTransferQuery,
} from './Inventory.gql'
import { ReceiveTransferDialog } from './ReceiveTransferDialog'
import {
  TRANSFER_LABELS,
  toTransferCreateInput,
  toTransferUpdateInput,
  toTransferValues,
  transferDiff,
  transferSchema,
} from './schemas/transfer'
import { FLAT_MODE_TRANSFERS } from './transfer-status'
import { TransferStatusBadge } from './TransferStatusBadge'

type Transfer = InventoryTransferQuery['inventoryTransfer']

const LIST = '/inventory/transfers'

const EVENT_LABELS: Record<InventoryTransferAction, string> = {
  CREATED: 'Created',
  SHIPPED: 'Shipped',
  RECEIVED: 'Received',
  CANCELLED: 'Cancelled',
}

// /inventory/transfers/new
export function InventoryTransferCreatePage() {
  return <TransferForm />
}

// /inventory/transfers/:id - a draft is a form, a transfer in transit keeps only its note editable, and one that was
// received or cancelled is there to read
export function InventoryTransferEditPage() {
  const { id = '' } = useParams<{ id: string }>()
  const { data, loading, error, refetch } = useQuery(InventoryTransferDocument, { variables: { id }, skip: !id })

  // Only the first load blanks the page - a refetch after a save must not unmount the form under the admin
  if (loading && !data) return <p className="px-6 py-6 text-sm text-muted-foreground">Loading transfer…</p>
  if (error && !data) {
    return (
      <div className="px-6 py-6">
        <LoadError title="Couldn't load the transfer" message={error.message} onRetry={() => void refetch()} retrying={loading} />
      </div>
    )
  }
  if (!data?.inventoryTransfer) return <p className="px-6 py-6 text-sm text-muted-foreground">Transfer not found.</p>
  // Keyed on what decides the form's shape, so a draft that ships under the admin starts a fresh form
  return <TransferForm key={`${data.inventoryTransfer.id}:${data.inventoryTransfer.status}`} transfer={data.inventoryTransfer} />
}

function TransferForm({ transfer }: { transfer?: Transfer }) {
  const navigate = useNavigate()
  const { has } = usePermissions()
  const canManage = has('inventory.manage')
  const isFlatMode = useQuery(InventoryModeDocument, { fetchPolicy: 'cache-first' }).data?.inventoryMode === 'FLAT'

  const isEdit = !!transfer
  const status = transfer?.status ?? 'DRAFT'
  // A draft is all the admin's to change; in transit only the note is; after that nothing. Flat mode refuses a new one
  const isDraft = status === 'DRAFT'
  const canSave = canManage && (isDraft || status === 'IN_TRANSIT') && !(isFlatMode && !isEdit)

  const locationsQuery = useQuery(InventoryLocationOptionsDocument)
  const locations = useMemo(() => {
    const all = [...(locationsQuery.data?.inventoryLocations ?? [])]
    // The transfer's own two are known before the list loads, and stay named if one is ever missing from it
    for (const own of transfer ? [transfer.source, transfer.destination] : []) {
      if (!all.some((l) => l.id === own.id)) all.push(own)
    }
    return all.sort((a, b) => a.name.localeCompare(b.name))
  }, [locationsQuery.data, transfer])
  const locationName = useCallback((id: string) => locations.find((l) => l.id === id)?.name ?? '', [locations])
  const locationOptions = useMemo(
    () => locations.map((l) => ({ value: l.id, label: l.isActive ? l.name : `${l.name} (inactive)` })),
    [locations],
  )
  const diff = useMemo(() => transferDiff(locationName), [locationName])

  const [createTransfer] = useMutation(CreateInventoryTransferDocument)
  const [updateTransfer] = useMutation(UpdateInventoryTransferDocument)
  // The id a create came back with, for the navigation that follows it
  const createdId = useRef<string | null>(null)

  // Keyed on the record - it's the form's defaultValues and what the diff and stored draft compare to
  const baseline = useMemo(() => toTransferValues(transfer), [transfer])

  const record = useRecordForm({
    id: 'inventory-transfer',
    title: 'Transfer',
    label: transfer ? `Transfer · ${transfer.number}` : 'New transfer',
    isEdit,
    baseline,
    schema: transferSchema,
    diff,
    // The status is part of the key: work stored on a draft must not be offered back once it has shipped
    persist: { routeKey: `inventory-transfer:${transfer ? `${transfer.id}:${transfer.status}` : 'new'}` },
    submit: async (value) => {
      if (!transfer) {
        const res = await createTransfer({ variables: { input: toTransferCreateInput(value) } })
        createdId.current = res.data?.createInventoryTransfer.id ?? null
        return
      }
      await updateTransfer({ variables: { input: toTransferUpdateInput(transfer.id, transfer.status, baseline, value) } })
    },
    // A new draft opens on its own page, where it can be shipped; an edit stays where it is
    onSaved: transfer ? undefined : () => navigate(createdId.current ? `${LIST}/${createdId.current}` : LIST),
  })
  const { form, draft } = record
  const clash = (field: string) => <ClashNote draft={draft} field={field} />

  const [picking, setPicking] = useState(false)

  // The three steps of a transfer's life. Each answers with the whole transfer, so the page follows from the cache -
  // and a new status remounts the form (see the key above)
  const [shipTransfer] = useMutation(ShipInventoryTransferDocument)
  const [cancelTransfer] = useMutation(CancelInventoryTransferDocument)
  const [step, setStep] = useState<'ship' | 'receive' | 'cancel' | null>(null)
  // Shipping sends what is saved, not what is on screen - so it waits for the Save
  const unsaved = record.registry.isDirty
  // Lines whose product was deleted: nothing to edit, and no stock moves for them
  const orphaned = (transfer?.lines ?? []).filter((l) => !l.productId)

  return (
    <RecordFormPage
      record={record}
      backTo={LIST}
      backLabel="Back to transfers"
      title={transfer ? transfer.number : 'New transfer'}
      meta={
        transfer ? (
          <span>
            {transfer.source.name} → {transfer.destination.name}
          </span>
        ) : (
          <span>A draft moves no stock. It leaves the source when the transfer is shipped.</span>
        )
      }
      badges={transfer ? <TransferStatusBadge status={transfer.status} /> : undefined}
      createLabel="Create transfer"
      actions={
        !transfer ? (
          <Button type="button" variant="outline" size="sm" asChild>
            <Link to={LIST}>Cancel</Link>
          </Button>
        ) : canManage && (isDraft || status === 'IN_TRANSIT') ? (
          <>
            <Button type="button" variant="outline" size="sm" onClick={() => setStep('cancel')}>
              Cancel transfer
            </Button>
            {isDraft ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={unsaved || isFlatMode}
                title={unsaved ? 'Save your changes first - shipping sends what is saved' : undefined}
                onClick={() => setStep('ship')}
              >
                Ship
              </Button>
            ) : (
              <Button type="button" variant="outline" size="sm" disabled={isFlatMode} onClick={() => setStep('receive')}>
                Receive
              </Button>
            )}
          </>
        ) : null
      }
      labels={TRANSFER_LABELS}
      readOnly={!canSave}
    >
      {/* empty:hidden - the banner renders nothing outside flat mode, and the wrapper would still draw its padding */}
      <div className="px-6 py-4 empty:hidden">
        <FlatModeDormancyBanner>{FLAT_MODE_TRANSFERS}</FlatModeDormancyBanner>
      </div>

      <DetailPageSection
        title="Route"
        description={
          isDraft
            ? 'Where the stock leaves and where it goes. Shipping takes it off the first; receiving adds it to the second.'
            : 'Fixed once the transfer has shipped.'
        }
      >
        {isDraft ? (
          <div className="grid grid-cols-1 items-start gap-4 sm:grid-cols-2">
            <form.AppField name="sourceLocationId">
              {(f) => <f.SelectField id="transfer-source" label="From" placeholder="Pick a location" options={locationOptions} note={clash('sourceLocationId')} />}
            </form.AppField>
            <form.AppField name="destinationLocationId">
              {(f) => <f.SelectField id="transfer-destination" label="To" placeholder="Pick a location" options={locationOptions} note={clash('destinationLocationId')} />}
            </form.AppField>
          </div>
        ) : (
          <dl className="grid grid-cols-1 gap-4 text-sm sm:grid-cols-2">
            <div className="grid gap-1">
              <dt className="text-muted-foreground">From</dt>
              <dd className="font-medium">{transfer?.source.name}</dd>
            </div>
            <div className="grid gap-1">
              <dt className="text-muted-foreground">To</dt>
              <dd className="font-medium">{transfer?.destination.name}</dd>
            </div>
          </dl>
        )}
        <form.Subscribe selector={(s) => s.values.destinationLocationId}>
          {(destinationId) => {
            const destination = locations.find((l) => l.id === destinationId)
            // Still allowed - the stock has to be able to get there before the location opens
            if (!destination || destination.isActive || status === 'CANCELLED') return null
            return (
              <Alert variant="warning">
                <AlertTitle>{destination.name} is inactive</AlertTitle>
                <AlertDescription>
                  The transfer can still go there, but stock at an inactive location can't be sold until the location is
                  active again.
                </AlertDescription>
              </Alert>
            )
          }}
        </form.Subscribe>
      </DetailPageSection>

      <DetailPageSection
        title="Lines"
        description={
          isDraft
            ? 'One line per product. Nothing is held for a draft - the quantities are checked against the source when it ships.'
            : 'What was shipped, and what arrived.'
        }
      >
        {isDraft ? (
          <form.Field name="lines" mode="array">
            {(lines) => (
              <div className="grid gap-3">
                <div className="rounded-md border">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="w-48">SKU</TableHead>
                        <TableHead>Product</TableHead>
                        <TableHead className="w-36">Quantity</TableHead>
                        <TableHead className="w-12" />
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {lines.state.value.length === 0 && orphaned.length === 0 && (
                        <TableRow>
                          <TableCell colSpan={4} className="text-center text-sm text-muted-foreground">
                            No lines yet. Add the products this transfer moves.
                          </TableCell>
                        </TableRow>
                      )}
                      {lines.state.value.map((line, i) => (
                        <TableRow key={line.productId}>
                          <TableCell>
                            <code className="font-mono text-xs">{line.sku}</code>
                          </TableCell>
                          <TableCell>{line.name || <span className="text-muted-foreground">-</span>}</TableCell>
                          <TableCell>
                            <form.Field name={`lines[${i}].quantity`}>
                              {(f) => (
                                <div className="grid gap-1">
                                  <Input
                                    type="number"
                                    min={0}
                                    step="any"
                                    inputMode="decimal"
                                    aria-label={`Quantity of ${line.sku}`}
                                    aria-invalid={f.state.meta.errors.length > 0 ? true : undefined}
                                    value={f.state.value}
                                    onChange={(e) => f.handleChange(e.target.value)}
                                    onBlur={f.handleBlur}
                                    className="h-8 w-28"
                                  />
                                  <FieldError field={f} />
                                </div>
                              )}
                            </form.Field>
                          </TableCell>
                          <TableCell>
                            <Button type="button" variant="ghost" size="icon" className="size-8" aria-label={`Remove ${line.sku}`} onClick={() => lines.removeValue(i)}>
                              <Trash2Icon className="size-4 text-destructive" />
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))}
                      {orphaned.map((line) => (
                        <TableRow key={line.id}>
                          <TableCell>
                            <code className="font-mono text-xs">{line.sku}</code>
                          </TableCell>
                          <TableCell className="text-sm text-muted-foreground">
                            Product deleted. No stock moves for this line, and it goes when the lines are next changed.
                          </TableCell>
                          <TableCell className="font-mono text-sm">{line.quantity}</TableCell>
                          <TableCell />
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
                <FieldError field={lines} />
                {clash('lines')}
                <Button type="button" variant="outline" size="sm" className="w-fit" onClick={() => setPicking(true)}>
                  <PlusIcon className="size-4" />
                  Add products
                </Button>
                <ProductPickerDialog
                  open={picking}
                  onOpenChange={setPicking}
                  title="Add products to the transfer"
                  description="Each product becomes one line with a quantity of 1. Set the quantities on the transfer."
                  takenIds={new Set(lines.state.value.map((l) => l.productId))}
                  takenLabel="On this transfer"
                  confirmLabel={(n) => (n === 0 ? 'Add products' : `Add ${n} product${n === 1 ? '' : 's'}`)}
                  onConfirm={(picks) => {
                    for (const { product } of picks) {
                      lines.pushValue({ productId: product.id, sku: product.sku, name: product.name ?? '', quantity: '1' })
                    }
                  }}
                />
              </div>
            )}
          </form.Field>
        ) : (
          <ShippedLines transfer={transfer!} />
        )}
      </DetailPageSection>

      <DetailPageSection title="Note" description="For whoever ships or receives it. It can still be changed while the transfer is in transit.">
        <form.AppField name="note">
          {(f) => <f.TextareaField id="transfer-note" aria-label="Note" rows={3} placeholder="Opening stock for the new shop" note={clash('note')} />}
        </form.AppField>
      </DetailPageSection>

      {transfer && (
        <>
          <ConfirmDialog
            open={step === 'ship'}
            onOpenChange={(open) => !open && setStep(null)}
            title={`Ship ${transfer.number}?`}
            description={`Every line leaves ${transfer.source.name} at once. Until the transfer is received at ${transfer.destination.name} or cancelled, that stock is in transit and can be sold nowhere. The route and the lines are fixed from here.`}
            confirmLabel="Ship transfer"
            busyLabel="Shipping…"
            onConfirm={async () => {
              await shipTransfer({ variables: { id: transfer.id } })
            }}
          />
          <ConfirmDialog
            open={step === 'cancel'}
            onOpenChange={(open) => !open && setStep(null)}
            title={`Cancel ${transfer.number}?`}
            description={
              isDraft
                ? "A draft holds no stock, so nothing moves. A cancelled transfer can't be reopened."
                : `Every line's shipped quantity goes back to ${transfer.source.name}. A cancelled transfer can't be reopened.`
            }
            confirmLabel="Cancel transfer"
            cancelLabel="Keep"
            busyLabel="Cancelling…"
            destructive
            onConfirm={async () => {
              await cancelTransfer({ variables: { id: transfer.id } })
            }}
          />
          <ReceiveTransferDialog open={step === 'receive'} onOpenChange={(open) => !open && setStep(null)} transfer={transfer} />
        </>
      )}

      {transfer && (
        <DetailPageSection title="Timeline" description="Who did what, and when.">
          <ul className="divide-y rounded-md border text-sm">
            {transfer.events.map((event) => (
              <li key={`${event.action}:${event.at}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                <span>
                  <span className="font-medium">{EVENT_LABELS[event.action]}</span>
                  {event.actorName ? <span className="text-muted-foreground"> by {event.actorName}</span> : null}
                </span>
                <span className="text-xs text-muted-foreground">{formatDateTime(event.at)}</span>
              </li>
            ))}
          </ul>
        </DetailPageSection>
      )}
    </RecordFormPage>
  )
}

// The lines of a transfer that has left: fixed, with what arrived beside what was sent once it has been received
function ShippedLines({ transfer }: { transfer: Transfer }) {
  const received = transfer.status === 'RECEIVED'
  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-48">SKU</TableHead>
            <TableHead>Product</TableHead>
            <TableHead className="w-28">Shipped</TableHead>
            {received && (
              <>
                <TableHead className="w-28">Received</TableHead>
                <TableHead>Shortfall</TableHead>
              </>
            )}
          </TableRow>
        </TableHeader>
        <TableBody>
          {transfer.lines.length === 0 && (
            <TableRow>
              <TableCell colSpan={received ? 5 : 3} className="text-center text-sm text-muted-foreground">
                This transfer has no lines.
              </TableCell>
            </TableRow>
          )}
          {transfer.lines.map((line) => {
            const short = line.shortfall ?? 0
            return (
              <TableRow key={line.id}>
                <TableCell>
                  <code className="font-mono text-xs">{line.sku}</code>
                </TableCell>
                <TableCell>
                  {line.productId ? line.productName || <span className="text-muted-foreground">-</span> : <span className="text-muted-foreground">Product deleted</span>}
                </TableCell>
                <TableCell className="font-mono text-sm">{line.quantity}</TableCell>
                {received && (
                  <>
                    <TableCell className="font-mono text-sm">{line.receivedQuantity ?? '-'}</TableCell>
                    <TableCell className="text-sm">
                      {short > 0 ? (
                        <span>
                          <span className="font-mono font-medium text-warning">{short} short</span>
                          {line.shortfallReason ? <span> · {line.shortfallReason.name}</span> : null}
                          {line.shortfallNote ? <span className="text-muted-foreground"> · “{line.shortfallNote}”</span> : null}
                        </span>
                      ) : (
                        <span className="text-muted-foreground">-</span>
                      )}
                    </TableCell>
                  </>
                )}
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}
