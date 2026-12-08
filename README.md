# Cold Store Occupancy & Rent Manager

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free, open-source tools for micro and small businesses in India and the Philippines.

Explainer: https://sreenivas-sadhu-prabhakara.github.io/cold-store-occupancy-rent-manager/

## What it does

Potato and produce cold stores rent space by the bag, by the month. This keeps those books in one place instead of an error-prone ledger:

- **Chamber occupancy** on any date — bags in, bags free, percent full, approximate weight, lots and depositors per chamber and for the store. A lot that would overfill a chamber on any day (back-dated entries included) is refused.
- **Lots in** with depositor, commodity, variety, grade, bag marks, chamber, bags, nominal weight and agreed rent per bag-month. Each lot gets the next **storage receipt** number (`R-0001` …) and a printable receipt.
- **Bags out** — part or all of a lot — with a numbered, printable **exit bill** (`B-0001` …): bags × rent × chargeable months, plus an optional handling charge per bag and an optional tax rate. Previewed before issue, frozen once issued, voidable but never deleted.
- **Rent accrued automatically** on bags still in store, to the end of any day, per lot and in total.
- **Payments and advances** against each lot; billed, paid and due for every lot and the whole store.
- **Gate register** of every movement in and out between two dates, and a **CSV** of the stock and rent register.

All money is integer paise; amounts are rounded half-up once on the bill total.

## Who it's for

Standalone cold-storage operators in India — mainly potato stores, also onion, apple, dry chilli and other produce stored by farmers and traders on rent.

## The rules it implements

| Rule | Source | How the tool handles it |
|---|---|---|
| State cold-storage licensing | State Acts, e.g. West Bengal Cold Storage (Licensing and Regulation) Act, 1966; Uttar Pradesh Cold Storage Regulation Act, 1976 | Your licence number prints on every receipt and bill. No state's receipt format, rent schedule or season dates are encoded — rent is charged exactly as you set it. Check your licence conditions and current state notifications. |
| Warehouse registration and negotiable receipts | Warehousing (Development and Regulation) Act, 2007 (WDRA) | Optional WDRA registration number printed on documents. The receipt states that it is **not** a negotiable warehouse receipt. |
| GST on storage of agricultural produce | Notification No. 12/2017–Central Tax (Rate) (exemption) | Tax rate on exit bills defaults to 0% and is a user setting labelled "check current rules". |
| Rent per bag-month | Your rate card | Per-lot rate; part month as a full month, half/full by a day limit, or by the day (1/30); optional minimum months and season cap (equal values = flat season rent). |

How a period is counted: the in-day counts, the out-day does not (1 Mar → 1 Apr = 1 month); a month ends on the same date next month or that month's last day (31 Jan → 28 Feb = 1 month). Accrued rent treats bags still in at the end of a day as leaving the next morning.

## Install and run

Go 1.25+, standard library only.

```sh
go build -o cold-store-occupancy-rent-manager .
./cold-store-occupancy-rent-manager                  # http://127.0.0.1:8080/
./cold-store-occupancy-rent-manager -addr 127.0.0.1:8137 -data ~/cold-store-books.json

gofmt -l . && go vet ./... && go test ./...
```

Start under **Store & chambers**: store name, licence number, rent rules, and each chamber's capacity in bags. Then book lots in.

Data lives in one JSON file (`-data`), written atomically with owner-only permissions. The tool binds to loopback and makes no outbound network calls.

Layout: `internal/coldstore/` pure domain logic and tests (dates, money, rent periods, book, occupancy, receipts/bills, CSV); `server.go` stdlib JSON API; `store.go` the data file; `web/` the embedded interface; `docs/` the Pages explainer.

## Scope and accuracy

- **Not legal or tax advice.** No statutory rate, rent schedule, season date or receipt format is built in; every charge is a setting you control.
- The storage receipt is the store's own receipt, **not** a negotiable warehouse receipt (e-NWR) under the WDRA framework, and it is not connected to any repository or portal.
- Does **not** move part of a lot between chambers — correct the whole lot's chamber, or release and re-book. (Judgement call: keeps each lot in one chamber so occupancy stays exact.)
- Does **not** track loans/advances against pledged stock with interest, weighbridge weights, temperature, shrinkage, or season-end disposal of unclaimed stock.
- Weight is nominal (bags × kg per bag as declared), not a weighment.
- Capacity is counted in bags only; mixed bag sizes in one chamber are not weighted.
- Single user, single machine; no login. Keep the data file in a backed-up folder.

## Licence

MIT — see [LICENSE](LICENSE).
