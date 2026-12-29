- **`inventory.stock.changed` carries two more fields and can carry three more `Reason` values.** `AdjustmentReason`
  is the code of the adjustment reason on a `manual_adjustment` that was given one, and `TransferID` the transfer's
  id on a transfer movement; both are null otherwise. A transfer arrives as `transfer_shipped`, `transfer_received`
  or `transfer_cancelled`, one event per line. A subscriber that rejects a `Reason` it doesn't know needs to let
  these through.
- **A stock adjustment made with an API token is recorded against its integration.** The ledger named nobody for such a
  write before; the stock history and a transfer's timeline now show the integration's name. Earlier rows are not
  backfilled.
- **A location that a stock transfer names can't be deleted.** `deleteInventoryLocation` refuses with
  `INVENTORY_LOCATION_IN_USE`, whatever the transfer's status - deactivate the location instead.
- **`skelet cli inventory migrate-mode` refuses while a transfer is in transit**, on a dry run too, with
  `INVENTORY_TRANSFERS_IN_TRANSIT` and the numbers of the transfers to receive or cancel first. In flat mode a
  transfer can be read and cancelled, and not created, shipped or received.
- **Five migrations add the reasons, the transfers and three columns on the stock ledger.** They apply at boot and
  change no stored quantity. Rolling back the last one (`inventory_ledger_transfers`) deletes the ledger rows of
  transfers - the stock levels keep their quantities, the record of how they got there is lost.
