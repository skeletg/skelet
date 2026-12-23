- **Tax rates that stack on a tax-inclusive price share that price.** Each rate was worked
  out as if it were the only one in the price, so two or more together took more tax out of
  it than it held - 5% and 7% in a 112.00 price came to 12.66 instead of 12.00. The rates
  now split the tax the price contains, to the cent.
- **A second partial refund doesn't take back loyalty credit twice.** Points spent before a
  refund are recovered from store credit, and every later refund on the customer took the
  whole shortfall again. Each refund now recovers only its own points.
- **Removing an add-on re-reads the option rules that priced its item.** A rule such as
  "500 off with the plan" stayed on the item after the plan line was removed, through to
  the order. The item is priced by the rules its remaining choices meet.
- **Stock on a line that doesn't ship is consumed when its order is fulfilled.** Such a
  line is never in a shipment, so its reservation stayed on the fulfilled order: the units
  couldn't be sold and still counted as on hand. `order.fulfillment_created` carries those
  lines as `CompletedUnshipped` on the shipment that fulfils the order. Orders fulfilled
  before this keep their reservation until stock is adjusted.
- **A sync webhook's answer is read whole or not at all.** A 2xx whose body stalled or was
  cut off was read as whatever had arrived - often nothing, which approves - and a veto
  longer than 4 KiB stopped parsing, which a `fail_open` webhook forgives. The answer is now
  read up to 64 KiB, and an incomplete or oversized one is a failed delivery.
- **A `fail_closed` pricing provider that answers without a price refuses the cart
  operation.** A missing or negative `unitPriceCents` fell back to the catalog price under
  either policy - the one outcome `fail_closed` is there to prevent.
- **Carriers, fee plugins and the tax provider are asked before the order's transaction
  opens.** A slow one held a database connection and the stock rows being reserved for as
  long as it took to answer. They are asked again inside only when a plugin on
  `order.placing` claims shipping or changes the discount.
