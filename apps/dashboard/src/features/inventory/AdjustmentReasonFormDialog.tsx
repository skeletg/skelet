import { useMutation } from '@apollo/client/react'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { FormDialogBody } from '@/components/form/FormDialogBody'
import { useDialogForm } from '@/components/form/useDialogForm'
import { CreateInventoryAdjustmentReasonDocument, UpdateInventoryAdjustmentReasonDocument } from './Inventory.gql'
import {
  reasonSchema,
  toReasonCreateInput,
  toReasonUpdateInput,
  toReasonValues,
  type ExistingReason,
} from './schemas/adjustment-reason'

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  existing?: ExistingReason | null
  onSaved: () => void
}

export function AdjustmentReasonFormDialog({ open, onOpenChange, ...props }: Props) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <AdjustmentReasonForm {...props} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  )
}

// Lives inside DialogContent, so each open mounts it fresh from `existing`
function AdjustmentReasonForm({ existing, onSaved, onClose }: Omit<Props, 'open' | 'onOpenChange'> & { onClose: () => void }) {
  const [create] = useMutation(CreateInventoryAdjustmentReasonDocument)
  const [update] = useMutation(UpdateInventoryAdjustmentReasonDocument)
  const dialog = useDialogForm({
    baseline: toReasonValues(existing),
    schema: reasonSchema,
    submit: async (value) => {
      if (existing) await update({ variables: { input: toReasonUpdateInput(existing.id, value) } })
      else await create({ variables: { input: toReasonCreateInput(value) } })
    },
    onSaved: () => {
      onClose()
      onSaved()
    },
  })
  const { form } = dialog

  return (
    <FormDialogBody
      dialog={dialog}
      title={existing ? 'Edit adjustment reason' : 'New adjustment reason'}
      description={
        existing
          ? 'A new name shows everywhere the reason was already used.'
          : 'A reason an admin can pick when they change stock by hand, or record when a transfer arrives short.'
      }
      submitLabel={existing ? 'Save changes' : 'Create reason'}
      onCancel={onClose}
    >
      <form.AppField name="name">{(f) => <f.TextField id="reason-name" label="Name" placeholder="Sample given away" />}</form.AppField>
      <form.AppField name="code">
        {(f) => (
          <f.TextField
            id="reason-code"
            label="Code"
            placeholder="sample"
            disabled={!!existing}
            hint={
              existing
                ? "The code can't change: integrations and imports send it."
                : 'Lowercase letters, numbers, underscores and hyphens. Integrations and imports send it, so it stays as it is once created.'
            }
          />
        )}
      </form.AppField>
      <form.AppField name="sortOrder">
        {(f) => <f.NumberField id="reason-sort" label="Sort order" className="w-24" />}
      </form.AppField>
      <form.AppField name="isActive">
        {(f) => (
          <f.SwitchField
            id="reason-active"
            label="Active"
            description="An inactive reason can't be picked for a new stock change. It still shows wherever it was used."
          />
        )}
      </form.AppField>
    </FormDialogBody>
  )
}
