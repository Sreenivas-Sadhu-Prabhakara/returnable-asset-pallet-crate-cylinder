# Returnable Asset Ledger (pallet, crate, cylinder, keg)

An issue and return ledger for returnable assets, kept per customer. It shows what each customer still holds, how long each unit has been out, and whether the deposit you hold covers it. Cylinders and kegs can carry printed QR tags.

It runs on your own machine, serves a small web interface from the binary itself, and keeps everything in one local JSON file. It makes **no outbound network call of any kind**.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/): free tools for small businesses in India and the Philippines.

**Explainer page:** <https://sreenivas-sadhu-prabhakara.github.io/returnable-asset-pallet-crate-cylinder/>

## What it does

- **An append-only ledger.** There are six entry kinds:
  - issue
  - return
  - lost (written off)
  - deposit received
  - deposit refunded
  - cancel

  No edit path and no delete path exist anywhere in the tool. A wrong entry is cancelled by a new entry that names it and gives a reason. Then the right one is recorded. Every entry keeps two dates: the date the user says it happened (the challan date) and the time the tool recorded it.
- **Every balance is derived.** Nothing outstanding is stored. Each view replays the whole ledger. The order is by date, then deposits in, counted issues, tagged moves, counted returns, losses and deposits out, then recording order. Tagged moves on one day keep the order they were recorded in, so a cylinder can come back from one customer and go out to another that day. A late-recorded entry gives the same totals as one recorded on time. An entry that would make any balance impossible, at any date, is refused before it is kept. That covers a return of more than is out, a tag that is with someone else, and a refund of more deposit than is held.
- **Outstanding and aging per customer**, as of any day, in 0–30, 31–60, 61–90 and over-90-day buckets. Untagged returns clear the **oldest** issue first (FIFO), so aging counts from the issue each unit still out went on.
- **Deposit tracking.** Per customer, the tool tracks deposit collected, refunded, forfeited and held. It compares the deposit held with the deposit due on what is out, using **each issue's own frozen per-unit rate**. A rate changed later reprices nothing already out. Shortfalls, leftover deposit with nothing out, and units over 90 days are flagged on the customer's card. When the deposit is left blank, the tool fills it in and says so. On an issue, that is quantity × the per-unit rate. On a return or a loss, it is the deposit actually taken on exactly the units cleared, never more: a waived or negotiated deposit is not paid back out of another asset's deposit. A partial return gets its share of an issue's deposit rounded down to the paisa or centavo, and the issue's last unit carries the remainder. A deposit received on its own (no assets moved) is not refunded with any return: it stays held, and is flagged once nothing is out.
- **QR-tagged assets.** Tags are registered in a numbered run (CYL-0001 to CYL-0050) or by pasting existing serials. The tool prints a QR label sheet with a built-in encoder (ISO/IEC 18004, level M, the same encoder as sibling Open MSME tools). Any scanner that types into a text box works. A tag can be with one customer at a time. A lost tag cannot go out again until its loss is cancelled. Scanning a tag the tool does not know gives a loud "not in this tool's register", never "not out".
- **Customer statement** with the balance and deposit held after each entry, printable, and as CSV. There is also an **outstanding CSV** for the whole book.
- **Look-alike guard.** Customer codes, names, asset-type codes and tags are matched with case, spaces and punctuation removed. "CYL-0001" and "cyl 0001" are one tag, and a second "Ravi Stores" is refused. Names one letter apart ("Ana Dairy" and "Anna Dairy") are allowed but shown beside each other's balance.

## Who it's for

Distributors, dairies, beverage bottlers, LPG dealers and 3PLs in India and the Philippines. Crates, pallets, cylinders and kegs go out with every delivery, and nobody can say which shop has the 200 that did not come back.

## The rules it implements

| Rule | What the tool does with it | Source | Read |
|---|---|---|---|
| CGST Act 2017, section 2(31), first proviso: "a deposit given in respect of the supply of goods or services or both shall not be considered as payment made for such supply unless the supplier applies such deposit as consideration for the said supply" | Marks every forfeited deposit (a "lost" entry) as possibly consideration on which GST may be due, on the customer card, the totals and the Lost form. **It calculates no GST, prints no rate and does not decide the time of supply.** | [CBIC tax information portal, CGST Act s. 2](https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/acts/2017_CGST_act/active/chapter1/section2_v1.00.html) | 29 Dec 2026 |
| Philippines | No rule is carried. The interface says so and points the user to their accountant. Forfeitures are still marked. | none | 29 Dec 2026 |
| Aging buckets 30/60/90, FIFO matching of untagged returns | A bookkeeping convention, not law. Stated in the interface. | none | n/a |

The rule text lives in one file, `internal/ledger/rules.go`, and the interface reads it from there.

## Install and run

You need Go 1.25 or later. The tool uses the standard library only.

```sh
go build -o asset-ledger .
./asset-ledger -addr 127.0.0.1:8080 -data ./returnable-asset-pallet-crate-cylinder-data.json
```

Open the address it prints. Run the tests with `go test ./...`.

The data file holds customer names and deposit amounts. It is written with mode `0600`, so only the account that runs the tool (and an administrator of the machine) can read it. A save writes a temporary file and renames it over the old one. An empty, cut-off or unreadable data file is refused at start-up with a message, never opened as an empty ledger. Exported file names carry a date, never a customer's name or code.

## Scope and accuracy: what it does NOT do

- It does **not** calculate GST or any tax, raise an invoice for a lost asset, or bill the shortfall above a forfeited deposit.
- It does **not** know how many untagged crates or pallets you own in total, only how many are out. The yard count is shown for tagged types only.
- It has **no camera scanner**. Use a hardware scanner or a scanner app that types into the box. The QR encoder's output was decoded back correctly by Chromium's built-in barcode reader. It has not been tested with every hardware scanner, so print and scan one test label before a batch.
- It **syncs with nothing**. One computer, one data file. There is no multi-user locking beyond a single process.
- It sends **no SMS, WhatsApp or email** reminders.
- It is **not tamper-evident**. The file is append-only by the tool's own rules, but someone with access to the file could edit it. The tool replays the file on every view and shows a loud error if the file no longer adds up. It does not detect a consistent hand edit.
- Aging buckets are fixed at 30, 60 and 90 days.
- A statement is your own record for your conversation with a customer. It is not a legal document.

## Related Open MSME tools

- [Dispute-Proof ePOD](https://sreenivas-sadhu-prabhakara.github.io/dispute-proof-epod-otp-photo/): proof of delivery with OTP and photo.
- [Digital Consignment Note (Bilty/LR)](https://sreenivas-sadhu-prabhakara.github.io/digital-consignment-note-bilty-lr/).
- [Scan-Verified Pick List & Packing Slip](https://sreenivas-sadhu-prabhakara.github.io/scan-verified-pick-list-packing-slip/).

## Licence

MIT. See `LICENSE`.
