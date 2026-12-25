import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { minorToText, moneyStep, parseNumberText, textToMinor } from '@/shared/schemas/fields'
import { MAX_PRICE_REASON } from '../schemas/setPrice'

// An offer line's unit price, applied when the field is left - like the quantity beside it. A
// price the admin set holds through checkout; reset puts a catalog line back on its catalog price.
// A set price can carry a note saying why, which the order line keeps - reason is null on a line that takes none.
// Coupons and promotions leave a set price alone unless the box says they apply
export function LinePrice({
  unitPrice,
  currency,
  reason,
  promotionsApply,
  override,
  canReset,
  onCommit,
  onReset,
}: {
  unitPrice: number
  currency: string
  reason: string | null
  promotionsApply: boolean
  override: boolean
  canReset: boolean
  onCommit: (cents: number, reason: string, promotionsApply: boolean) => void
  onReset: () => void
}) {
  const [value, setValue] = useState(minorToText(unitPrice, currency))
  const [why, setWhy] = useState(reason ?? '')
  const commit = () => {
    const n = parseNumberText(value)
    const cents = textToMinor(value, currency)
    if (n !== null && n >= 0 && cents !== unitPrice) onCommit(cents, why.trim(), override && promotionsApply)
    else setValue(minorToText(unitPrice, currency))
  }
  const blurOnEnter = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') e.currentTarget.blur()
  }
  return (
    <div className="grid gap-1">
      <div className="flex items-center gap-1">
        <Input
          type="number"
          min={0}
          step={moneyStep(currency)}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onBlur={commit}
          onKeyDown={blurOnEnter}
          className="w-24 tabular-nums"
          aria-label="Unit price"
        />
        {override && canReset && (
          <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={onReset}>
            Reset
          </Button>
        )}
      </div>
      {override && reason !== null && (
        <Input
          value={why}
          maxLength={MAX_PRICE_REASON}
          onChange={(e) => setWhy(e.target.value)}
          onBlur={() => {
            if (why.trim() !== reason) onCommit(unitPrice, why.trim(), promotionsApply)
          }}
          onKeyDown={blurOnEnter}
          placeholder="Why this price"
          className="h-7 text-xs"
          aria-label="Reason for the price"
        />
      )}
      {override && (
        <label className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <Checkbox checked={promotionsApply} onCheckedChange={(v) => onCommit(unitPrice, why.trim(), !!v)} />
          Promotions apply
        </label>
      )}
    </div>
  )
}
