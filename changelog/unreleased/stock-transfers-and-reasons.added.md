- **Stock can be moved between locations with a transfer.** **Inventory → Transfers** drafts one from a source, a
  destination and a line per product, then ships it, receives it and, if need be, cancels it. Shipping takes every
  line off the source at once and is refused whole, naming each short line, when the source can't cover it. Until the
  transfer is received its stock is in no location and salable nowhere; the product page shows it as **Incoming**.
  Receiving records what arrived per line, and anything short stays on the line with an optional reason and note.
  Cancelling in transit returns the stock to the source. Each transfer has a number (`TR-000001`) and a timeline of
  who did what. Admin API: `inventoryTransfers`, `inventoryTransfersCount`, `inventoryTransfer`,
  `createInventoryTransfer`, `updateInventoryTransfer`, `shipInventoryTransfer`, `receiveInventoryTransfer`,
  `cancelInventoryTransfer` and `InventoryItem.incoming`. Reading takes `inventory.view`; every write takes
  `inventory.manage` on every channel that lists each product on the transfer, as a stock adjustment does. See
  `docs/inventory.md`.
- **A stock adjustment can say why.** Editing a quantity on a product's **Inventory** section offers a reason and a
  note, which save with the page and show in its review. The reasons are the store's own list under **Inventory →
  Adjustment reasons**, seeded with six (received from supplier, returned to supplier, damaged, lost or stolen,
  found, stock count): a reason can be renamed, deactivated, and deleted while nothing has used it.
  `adjustInventoryLevel` takes an optional `reasonCode`, and the stock import a `reason` option beside `note`. Admin
  API: `inventoryAdjustmentReasons` and its create, update and delete mutations.
- **A product's page shows how its stock was changed.** Under the locations table, a history lists the product's
  adjustments and transfer movements newest first - the date, the location, the signed change, the reason, the note
  and who made it, with a transfer's number linking to the transfer. Admin API: `productStockHistory` and
  `productStockHistoryCount`. What orders reserve and release is not in it.
- **Plugins can extend the two new lists** through the `inventory.transfers` and `inventory.adjustment-reasons` list
  targets.
