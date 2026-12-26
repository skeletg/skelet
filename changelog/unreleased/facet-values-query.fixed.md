- **A selected filter value past the cap stays in its panel.** `browseProducts` returns every selected value of a
  facet even when the per-facet cap would have cut it, so its box is ticked and can be unticked there, and its chip
  shows the value's name.
- **The Postgres search tier honours the facet cap.** It returned 50 values per facet whatever **Max filter values
  per facet** said; it now follows the setting, up to 200.
