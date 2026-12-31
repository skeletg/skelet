- **A location that is switched off sells nothing.** Stock at an inactive location still counted towards what its
  channels could sell, and orders were still allocated from it; only pickup left it out. It is now left out of a
  channel's salable quantity, of allocation and of the origin preview until it is switched back on. A hold placed
  there before it was switched off still ships from it, and a channel whose locations are all inactive refuses a
  tracked product as out of stock. **On upgrade, products stocked only at inactive locations go out of stock** -
  check Inventory → Locations for any switched off by mistake. Go code that calls `inventory.Service.CreateLocation`
  has to set `IsActive: true` to get a location that sells: the GraphQL mutation defaults to active, the struct's
  zero value does not, and a test fixture that left it out now reads "only 0 left in stock".
- **Search indexes a backorderable product as in stock**, as its product page already reported it. A listing
  filtered to "in stock" now includes products that are sold on backorder. Run `skelet cli search reindex` once
  after upgrading: `is_in_stock` is corrected product by product otherwise, as each one's stock next moves.
