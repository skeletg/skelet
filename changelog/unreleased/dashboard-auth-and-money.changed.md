- **`centsToDollars` and `dollarsToCents` are gone from the dashboard's `shared/schemas/fields`.**
  `minorToText(amount, currency)` and `textToMinor(text, currency)` replace them and take the
  currency, with `moneyStep(currency)` for a number input's step. The `Card` component is removed;
  sections are flat `rounded-md border` blocks.
- **Experiment revenue and a customer's activity totals show no guessed "$".** Where the API gives
  no currency they are plain numbers, as the promotion figures already were.
