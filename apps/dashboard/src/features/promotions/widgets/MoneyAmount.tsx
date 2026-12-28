import { useContext, useState } from 'react'
import { Input } from '@/components/ui/input'
import { currencyDecimals, fromMinor, toMinor } from '@/lib/format'
import { moneyStep } from '@/shared/schemas/fields'
import type { WidgetProps } from '../SchemaForm'
import { moneyWhenHolds } from '../money'
import { MoneyContext } from './moneyContext'

// A money amount, stored in minor units. A params schema marks one with x-widget "money" - the same marker the backend
// reads to decide that a rule holding it needs a channel. The input says its own unit, so the property's title doesn't:
// the amount in the rule's currency when the form knows it, nothing to type when the rule has no channel, and the plain
// number of minor units where nothing says what the currency is
export function MoneyAmount(props: WidgetProps) {
  const money = useContext(MoneyContext)
  // core.bogo's value is an amount only when the discount is a fixed one - as a percentage it is basis points
  if (!moneyWhenHolds(props.schema, props.siblings)) return <MinorUnits {...props} />
  if (money === undefined) return <MinorUnits {...props} hint="In minor units - 1000 is 10.00" />
  if (money.currency === null) {
    return <MinorUnits {...props} disabled hint="An amount is in one currency, so this rule needs a channel first. Pick one under General." />
  }
  // Keyed, so a rule moved to a channel with another currency reads its stored amount afresh
  return <AmountIn key={money.currency} {...props} currency={money.currency} />
}

function MinorUnits({ schema, value, onChange, label, hint, disabled }: WidgetProps & { hint?: string; disabled?: boolean }) {
  return (
    <div className="grid gap-1">
      <Input
        type="number"
        aria-label={label}
        value={value == null ? '' : String(value)}
        min={schema.minimum}
        max={schema.maximum}
        disabled={disabled}
        onChange={(e) => {
          const raw = e.target.value
          if (raw === '') {
            onChange(undefined)
            return
          }
          const parsed = parseInt(raw, 10)
          onChange(Number.isNaN(parsed) ? undefined : parsed)
        }}
      />
      {hint ? <p className={disabled ? 'text-xs text-warning' : 'text-xs text-muted-foreground'}>{hint}</p> : null}
    </div>
  )
}

function AmountIn({ schema, value, onChange, label, currency }: WidgetProps & { currency: string }) {
  const minor = typeof value === 'number' ? value : null
  const show = (m: number | null) => (m == null ? '' : fromMinor(m, currency))
  // What the admin typed, beside the minor units it stood for - "12." and "12.345" stay on screen while they are not yet
  // an amount, and a value set from outside (a restored draft, a reset) replaces them
  const [typed, setTyped] = useState({ text: show(minor), minor })
  const text = typed.minor === minor ? typed.text : show(minor)
  const decimals = currencyDecimals(currency)
  const refused = text.trim() !== '' && toMinor(text, currency) === null
  return (
    <div className="grid gap-1">
      <div className="flex items-center gap-2">
        <Input
          type="number"
          inputMode="decimal"
          aria-label={label}
          aria-invalid={refused ? true : undefined}
          value={text}
          step={moneyStep(currency)}
          min={schema.minimum == null ? undefined : fromMinor(schema.minimum, currency)}
          max={schema.maximum == null ? undefined : fromMinor(schema.maximum, currency)}
          onChange={(e) => {
            const next = toMinor(e.target.value, currency)
            setTyped({ text: e.target.value, minor: next })
            onChange(next ?? undefined)
          }}
        />
        <span className="shrink-0 text-sm tabular-nums text-muted-foreground">{currency}</span>
      </div>
      {refused ? (
        <p className="text-xs text-destructive">
          {decimals === 0 ? `Not an amount in ${currency} - whole numbers only` : `Not an amount in ${currency} - at most ${decimals} decimals`}
        </p>
      ) : null}
    </div>
  )
}
