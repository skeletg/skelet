import { useState } from 'react'

// The header-Save -> SaveConfirmDialog round trip every staged-save page repeats: open the dialog,
// run saveAll on confirm, keep it open with the reason if anything throws. The reason is the error itself, read by
// the dialog's ErrorNotice - what was staged is untouched, so the admin can fix it or try again
//
//   const confirm = useSaveConfirm(saveAll)
//   <Button onClick={confirm.open} disabled={!isDirty}>Save</Button>
//   <SaveConfirmDialog {...confirm.dialogProps} scopeLabel={…} sections={dirtySections} />
export function useSaveConfirm(saveAll: () => Promise<unknown>) {
  const [isOpen, setIsOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<unknown>(null)

  async function onConfirm() {
    setError(null)
    setSaving(true)
    try {
      await saveAll()
      setIsOpen(false)
    } catch (err) {
      setError(err ?? new Error(''))
    } finally {
      setSaving(false)
    }
  }

  function onCancel() {
    if (saving) return
    setIsOpen(false)
    setError(null)
  }

  return {
    open: () => setIsOpen(true),
    saving,
    dialogProps: { open: isOpen, saving, error, onConfirm, onCancel },
  }
}
