# Inventory: adjustments, transfers and the stock history

Stock is a quantity per product per location. Three things change it: an order, somebody
setting the number, and a transfer between two locations. This page covers the last two,
the reasons an adjustment can carry, and how to read back what happened to a product's stock.

Locations, the store finder and pickup are in [store-availability.md](store-availability.md).
The two inventory modes are in
[permissions-enforcement.md](permissions-enforcement.md#inventory-modes) - everything here is
multi-location mode unless it says otherwise.

This is not a warehouse system. There are no bins, no pick lists and no purchase orders: a
location is one pile of stock, and a transfer moves part of one pile to another.

## The ledger

Every change to a location's stock is a row in `inventory_reservations`: the product, the
location, a signed quantity, a `reason`, when, and who. The reasons come in two kinds.

| Kind | Reasons | What a row does |
|---|---|---|
| A hold or its release | `order_placed`, `order_cancelled`, `order_fulfilled`, `order_returned`, `order_edited`, `order_deducted` | Moves the location's reserved counter |
| A movement | `manual_adjustment`, `transfer_shipped`, `transfer_received`, `transfer_cancelled` | Changes the quantity itself, and never the reserved counter |

Pruning (`PruneSettledReservations`) removes settled order chains only. A movement row is never
pruned, so the history below goes back as far as the store does.

## Adjusting stock

An adjustment sets a location's quantity. The difference from what was there is written to the
ledger as one `manual_adjustment` row, which can say why (a reason from the list below) and
carry a free-text note. Both are optional.

| From | How |
|---|---|
| The dashboard | A product's **Inventory** section: type the new quantity, and the row opens **Why it changed** with a reason and a note. They ride with the page's Save and show in its review beside the quantity |
| The API | `adjustInventoryLevel(input: { productId, locationId, newQuantity, reasonCode, note })` |
| An import | The **Stock levels** resource takes `--opt reason=<code>` and `--opt note=<text>`, applied to every adjustment the run makes - see [import-export.md](import-export.md) |

- A `reasonCode` that is not on the list, or names an inactive reason, refuses the change with
  `INVENTORY_REASON_UNKNOWN` and writes nothing. An import checks it before the first row, on a
  dry run too.
- The row records who made it: the admin, or for an API token the integration, shown by its
  name.
- Flat mode has one quantity per product, set through `syncProductInventory`, and takes no
  reason.

Who may adjust is unchanged: `inventory.manage` on every channel that lists the product, or
unscoped.

## Adjustment reasons

The list is the store's own, under **Inventory → Adjustment reasons**. A new install starts
with six:

| Code | Name |
|---|---|
| `received` | Received from supplier |
| `returned_to_supplier` | Returned to supplier |
| `damaged` | Damaged |
| `lost` | Lost or stolen |
| `found` | Found |
| `stock_count` | Stock count |

- **The code is fixed once created** - lowercase letters, digits, `-` and `_`. It is what the
  API, an import and a webhook payload carry. The name can be changed at any time, and every
  past entry then reads with the new name.
- **Deactivating** a reason takes it out of every picker and makes new changes refuse it. Past
  entries keep it.
- **Deleting** works only for a reason nothing ever used. One that is on a ledger row or a
  transfer line is refused with `INVENTORY_REASON_IN_USE` - deactivate it instead.
- Reading the list takes `inventory.view`. Changing it takes `inventory.manage` on every
  channel: the list is one global record set, with no channel of its own.

| Code | When |
|---|---|
| `INVENTORY_REASON_INVALID_CODE` | The code has a character outside the allowed set |
| `INVENTORY_REASON_NAME_REQUIRED` | The name is empty |
| `INVENTORY_REASON_CODE_TAKEN` | Another reason has the code |
| `INVENTORY_REASON_IN_USE` | Deleting a reason something used |
| `INVENTORY_REASON_NOT_FOUND` | The id names no reason |
| `INVENTORY_REASON_UNKNOWN` | A stock change names a code that does not exist or is inactive |

## Transfers

A transfer moves stock from one location to another in two steps, so that goods on a truck are
not sold from a shelf they have left and not sold from one they have not reached.

```
draft ──ship──▶ in transit ──receive──▶ received
  │                 │
  └────cancel───────┴──────────────────▶ cancelled
```

| Step | What happens to stock | Refused when |
|---|---|---|
| Create, edit a draft | Nothing. A draft holds no stock and checks none | The two locations are the same, a quantity is not above zero, a product is on two lines, or a product does not exist |
| Ship | Every line leaves the source at once, in one transaction | The transfer has no lines, is not a draft, or any line asks for more than the source has free |
| Receive | Each line's received quantity is added to the destination, whose level is created if the product had none there | The transfer is not in transit, or a received quantity is below zero or above what was shipped |
| Cancel a draft | Nothing | - |
| Cancel in transit | Every line's shipped quantity goes back to the source | The transfer is already received or cancelled |

- **A transfer has a number**, `TR-000001` and up, and is never deleted - cancel it instead.
- **"Free" at the source** is the quantity minus what is reserved there for orders. A shipment
  short on any line moves nothing, and the refusal names every short line:
  `TEE-BLUE-M asked 10, available 4; MUG-RED asked 2, available 0`.
- **Stock in transit is in no location.** It is salable nowhere and on no channel. The product
  page shows it as **Incoming** against the destination, and the API as
  `InventoryItem.incoming`.
- **In transit, the route and the lines are fixed.** Only the note can still change.
- **A shortfall is recorded, not moved.** When fewer arrive than were shipped, the difference
  stays on the line with an optional reason and note, and is added to neither location. If it
  turns up later, adjust the stock where it is.
- **A line left out of a receipt arrived in full.** A reason or a note on a line that arrived
  in full is refused rather than ignored.
- **An inactive destination is allowed.** The dashboard warns: stock there can't be sold until
  the location is active again.
- **A deleted product keeps its line**, with the SKU it had. The line moves nothing when the
  transfer is received.

### Who may do what

Reading transfers takes `inventory.view`. Every write takes `inventory.manage` and then the
same rule an adjustment has, applied to every product on the transfer: `inventory.manage` on
every channel that lists the product, or unscoped. Editing a draft checks the lines it already
holds as well as the lines sent, since replacing a line changes that product's transfer too.

### The API

| Operation | What it does |
|---|---|
| `inventoryTransfers(search, filter, limit, offset)`, `inventoryTransfersCount(search, filter)` | The list, newest first. `search` matches the number; `filter` takes `statuses`, `sourceLocationIds` and `destinationLocationIds`, each "any of these" |
| `inventoryTransfer(id)` | One transfer with its lines and its timeline of who did what |
| `createInventoryTransfer(input)` | A draft |
| `updateInventoryTransfer(input)` | Only the fields sent change. `lines` replaces the whole set. In transit, only `note` is accepted |
| `shipInventoryTransfer(id)`, `receiveInventoryTransfer(input)`, `cancelInventoryTransfer(id)` | The three steps |

A line carries `productId` and `productName` rather than the product itself: a product's
prices and content need `catalog.view`, which a caller reading transfers may not hold.

| Code | When |
|---|---|
| `INVENTORY_TRANSFER_NOT_FOUND` | The id names no transfer |
| `INVENTORY_TRANSFER_SAME_LOCATION` | Source and destination are the same |
| `INVENTORY_TRANSFER_LINE_QUANTITY` | A line's quantity is not above zero |
| `INVENTORY_TRANSFER_DUPLICATE_PRODUCT` | A product is on two lines |
| `INVENTORY_TRANSFER_PRODUCT_NOT_FOUND` | A line names a product that does not exist |
| `INVENTORY_TRANSFER_EMPTY` | Shipping a transfer with no lines |
| `INVENTORY_TRANSFER_WRONG_STATUS` | The step does not fit the status - a second ship or receive, a change to anything but the note in transit, any change after that |
| `INVENTORY_TRANSFER_INSUFFICIENT_STOCK` | A shipment the source can't cover, with the short lines in the message |
| `INVENTORY_TRANSFER_RECEIVED_QUANTITY` | A received quantity out of range, a line that is not on the transfer or is given twice, or a shortfall reason on a line with no shortfall |
| `INVENTORY_FLAT_MODE_PER_LOCATION` | Creating, shipping or receiving in flat mode |

### What a transfer holds on to

- **A location on any transfer can't be deleted** (`INVENTORY_LOCATION_IN_USE`), whatever the
  transfer's status. Deactivate it.
- **The inventory mode can't be migrated while a transfer is in transit.**
  `skelet cli inventory migrate-mode` refuses with `INVENTORY_TRANSFERS_IN_TRANSIT`, on a dry
  run too, and names the transfers to receive or cancel first: their stock is in neither mode's
  storage.
- **In flat mode** a transfer can be read and cancelled, so stock in transit can always be
  returned. It can't be created, shipped or received.

## The stock history

A product's **Inventory** section lists its adjustments and transfer movements, newest first, a
page at a time: the date, what it was, the location, the signed change, the reason, the note
and who made it. A transfer movement says whether it was shipped, received or cancelled and
links to the transfer.

- The API is `productStockHistory(productId, limit, offset)` with
  `productStockHistoryCount(productId)`, both behind `inventory.view`. `limit` defaults to 20
  and stops at 200.
- What orders reserve and release is not in the history. That is the Reserved column, and each
  order's own page.
- Nothing was backfilled. An adjustment made before reasons existed reads with none, and one
  made through an API token before then names nobody.
- Flat mode writes no such rows and shows no history.

## For integrators

`inventory.stock.changed` covers all of it - there are no `inventory.transfer.*` events. Its
payload gained two fields, both null when they don't apply:

| Field | Holds |
|---|---|
| `AdjustmentReason` | The code of the adjustment reason, on a `manual_adjustment` that was given one |
| `TransferID` | The transfer's id, under the three `transfer_` reasons |

A transfer sends one event per line per step: `transfer_shipped` as the source goes down,
`transfer_received` as the destination goes up, `transfer_cancelled` as the source gets a
shipment back. A receipt of zero on a line sends nothing for it. A subscriber that switches on
`Reason` has to let these three through.

A write made with an API token is recorded against its integration, so the history and a
transfer's timeline name the integration that did it.

## For plugin authors

The two new lists are list targets like any other: `inventory.transfers` and
`inventory.adjustment-reasons` - see [plugins.md](plugins.md).

**`inventory.channel_availability.changed`** is a bus event, not a webhook: what a channel can
sell changed with no stock moving. It fires after the write commits, when an active location
joins or leaves a channel's list (`SetChannelLocations`) and when a location on a channel's
list is switched on or off (`UpdateLocation`, once per channel it is assigned to). It carries
`ChannelID` and `ProductIDs` - the products with units at the locations concerned. A reorder,
an inactive location coming or going, a location with nothing on it, and flat mode publish
nothing. Subscribe to it wherever you subscribe to `inventory.stock.changed` in order to keep
something about a product's availability on a channel current; core's search indexer, cache
reactor and back-in-stock notifier all do.

**A write that touches more than one stock row takes its item locks first.** Two transactions
that each hold a row the other wants are a deadlock, and Postgres ends one of them a second
later with an error nobody can act on. So every such write - placing, cancelling, editing,
shipping or returning an order, and shipping, receiving or cancelling a transfer - calls
`Repository.LockItems` with the ids of every inventory item it will write, before its first
`UPDATE` or `SELECT ... FOR UPDATE` on `inventory_levels` or `inventory_items`. The locks are
advisory, per item, held to the end of the transaction, and always taken in item-id order,
which is what makes two writers queue instead of crossing. A new write path over several
stock rows has to do the same, or it brings the deadlock back for everybody else.
