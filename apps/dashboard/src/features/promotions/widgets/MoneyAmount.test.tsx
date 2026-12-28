import { useState } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { JSONSchema } from '../SchemaForm'
import { MoneyAmount } from './MoneyAmount'
import { MoneyContext, type MoneyContextValue } from './moneyContext'

// What this pins: an amount was a bare integer of minor units - 1000 for ten of whatever the channel sells in. With the
// rule's currency known it is typed and shown as 10.00 and still stored as 1000; on a rule with no channel it cannot be
// set at all; and where nothing says what the currency is (the tax rule form) it is the number input it was

const schema: JSONSchema = { type: 'integer', minimum: 1, 'x-widget': 'money' }

// Holds the value the way the rule form does - what the input stores comes back to it as its value
function Held({ start, onChange, ...props }: { start: unknown; onChange: (v: unknown) => void; schema: JSONSchema; siblings?: Record<string, unknown> }) {
  const [value, setValue] = useState(start)
  return (
    <MoneyAmount
      {...props}
      value={value}
      label="Discount amount"
      onChange={(v) => {
        setValue(v)
        onChange(v)
      }}
    />
  )
}

function mount(value: unknown, money?: MoneyContextValue, props: { schema?: JSONSchema; siblings?: Record<string, unknown> } = {}) {
  const onChange = vi.fn()
  const node = <Held start={value} onChange={onChange} schema={props.schema ?? schema} siblings={props.siblings} />
  render(money === undefined ? node : <MoneyContext.Provider value={money}>{node}</MoneyContext.Provider>)
  return { onChange, input: screen.getByRole('spinbutton', { name: 'Discount amount' }) as HTMLInputElement }
}

describe('MoneyAmount', () => {
  it('shows minor units as the amount in the channel’s currency, and stores what is typed as minor units', () => {
    const { input, onChange } = mount(1000, { currency: 'EUR' })
    expect(input.value).toBe('10.00')
    expect(screen.getByText('EUR')).toBeDefined()
    fireEvent.change(input, { target: { value: '12.5' } })
    expect(onChange).toHaveBeenLastCalledWith(1250)
  })

  it('takes a currency with no minor unit as whole numbers', () => {
    const { input, onChange } = mount(500, { currency: 'JPY' })
    expect(input.value).toBe('500')
    fireEvent.change(input, { target: { value: '750' } })
    expect(onChange).toHaveBeenLastCalledWith(750)
  })

  it('keeps what was typed while it is not yet an amount, and stores nothing for it', () => {
    const { input, onChange } = mount(1000, { currency: 'EUR' })
    fireEvent.change(input, { target: { value: '12.345' } })
    expect(onChange).toHaveBeenLastCalledWith(undefined)
    expect(input.value).toBe('12.345')
    expect(screen.getByText(/at most 2 decimals/)).toBeDefined()
    fireEvent.change(input, { target: { value: '' } })
    expect(onChange).toHaveBeenLastCalledWith(undefined)
  })

  it('cannot be set on a rule with no channel, and says why', () => {
    const { input } = mount(1000, { currency: null })
    expect(input.disabled).toBe(true)
    expect(screen.getByText(/needs a channel/i)).toBeDefined()
  })

  it('is the plain number of minor units where nothing says the currency', () => {
    const { input, onChange } = mount(1000)
    expect(input.value).toBe('1000')
    expect(input.disabled).toBe(false)
    fireEvent.change(input, { target: { value: '2500' } })
    expect(onChange).toHaveBeenLastCalledWith(2500)
    expect(screen.getByText(/minor units/i)).toBeDefined()
  })

  // core.bogo's value is cents only when the discount is a fixed amount - as a percentage it is basis points
  it('is an amount only while the siblings its schema names say so', () => {
    const bogo: JSONSchema = { type: 'integer', minimum: 0, 'x-widget': 'money', 'x-money-when': { get_kind: 'fixed' } }
    const percent = mount(5000, { currency: 'EUR' }, { schema: bogo, siblings: { get_kind: 'percent', value: 5000 } })
    expect(percent.input.value).toBe('5000')
    expect(screen.queryByText('EUR')).toBeNull()
    fireEvent.change(percent.input, { target: { value: '2500' } })
    expect(percent.onChange).toHaveBeenLastCalledWith(2500)
  })

  it('is an amount when they do', () => {
    const bogo: JSONSchema = { type: 'integer', minimum: 0, 'x-widget': 'money', 'x-money-when': { get_kind: 'fixed' } }
    const fixed = mount(500, { currency: 'EUR' }, { schema: bogo, siblings: { get_kind: 'fixed', value: 500 } })
    expect(fixed.input.value).toBe('5.00')
  })
})
