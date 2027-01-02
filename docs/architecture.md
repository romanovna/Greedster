# Greedster architecture

How Greedster is built, one level above the code. The rules for changing it are in [AGENTS.md](../AGENTS.md); this page explains the shape they protect.

## Goals and constraints

- A family keeps one shared ledger of income and expenses on several devices: Windows and Linux computers and Android phones.
- No server and no account. Every device holds the whole ledger in its own SQLite file and syncs with the others over the home LAN.
- Devices run different app versions, go offline for weeks and edit the same entries at the same time. The ledger must still converge on every device.
- The worst bugs are lost data and devices that stop syncing. Every design choice below trades something else for these two.
- The dependency budget is Fyne (UI), go-sqlite3 (storage) and gopdf (bank statements), and in the Android APK alone ZXing (reads QR codes) and ONNX Runtime with networks of PaddleOCR (read the print of receipts). Everything else is the Go standard library.

## System context

```mermaid
flowchart LR
    subgraph LAN["Home LAN"]
        A["Greedster<br/>Papa's laptop"]
        B["Greedster<br/>Mama's laptop"]
        C["Greedster<br/>Mama's phone"]
    end
    N["Neighbour's Greedster<br/>(another family)"]
    R["Rate source<br/>cdn.jsdelivr.net currency-api"]
    G["Releases<br/>github.com"]
    F["Files: family file, CSV, bank PDF"]

    A <-->|"UDP 47231 discovery<br/>HTTP 47231 sealed sync"| B
    B <--> C
    A <--> C
    N -. "sees only sealed bytes, gets 403" .- A
    A -->|"HTTPS: USD rates by date"| R
    A -->|"HTTPS: latest version, once a day"| G
    F -->|"import / export"| A
```

| External party | What flows | Trust |
|---|---|---|
| Family devices | Every cell of the ledger, sealed with the family key | Trusted once they prove the key |
| Other devices on the LAN | Discovery broadcasts, refused sync requests | Untrusted: never read past the header |
| Rate source | Units of each currency per 1 USD for a date | Untrusted: values bounded before use. Asked by entry date, so it sees which days have entries, but no sums or categories |
| Releases on GitHub | The version of the latest release, asked once a day, and what is new in it | Untrusted: only a version like `0.4.0` is taken from the answer, and of the news pieces of up to 80 letters, shown as plain text. The file is downloaded by the browser over HTTPS: Android checks its signature, Windows and Linux have nothing to check it by. GitHub sees the address that asks, and nothing about the family |
| Family file | The whole ledger of one family, both ways | Untrusted until its box opens under the family key, then as a family device |
| CSV and PDF files | Entries to import, entries to export | Untrusted: validated, confirmed by the user |

## Components

```mermaid
flowchart TB
    main["cmd/greedster<br/>wiring: Fyne app, window, DB path"]
    subgraph ui["internal/ui (Fyne, headless-testable)"]
        win["window: hamster header, month list, totals charts, dock"]
        look["theme: palette, Nunito, hamster drawn as SVG"]
        forms["forms: entry, settings, families"]
        imp["import: progress, questions, writes entries"]
        rest["restore from backup"]
        i18n["i18n: Russian source, English table"]
    end
    subgraph importer["internal/importer (pure Go)"]
        parse["readers: CSV, PDF statements, family accounts and transfers"]
    end
    subgraph receipt["internal/receipt (pure Go)"]
        sum["a receipt's QR code or print: sum, date, currency"]
    end
    subgraph ledger["internal/ledger (pure Go + SQLite)"]
        store["Store: cells, entries, monthly entries, totals, rates, meta"]
        lan["LAN: discovery, sync server, family file load, one for all families"]
        node["Node: one family's sync, family file and rate fetcher"]
        crypto["crypto: family code, HKDF keys, sealed box"]
        home["Home: ledgers on the device, device.db"]
        backup["backups, restore"]
        amount["amounts: parse and format minor units"]
    end
    db[("greedster.db<br/>SQLite, one per family")]
    dev[("device.db<br/>SQLite")]

    main --> ui
    main --> ledger
    ui --> ledger
    ui --> importer
    ui --> receipt
    main -->|"Android: runs its networks"| receipt
    importer --> ledger
    receipt --> ledger
    home --> store
    home --> dev
    store --> db
    node --> store
    node --> crypto
    lan --> node
    backup --> store
```

| Package | Owns | Must not |
|---|---|---|
| `cmd/greedster` | Creating the Fyne app and window, opening the device's `Home`, asking a phone for its time zone and camera, running the networks that read print | Hold any logic |
| `internal/ui` | Screens, dialogs, import questions and progress, translations, theme | Import `fyne.io/fyne/v2/app`, so tests render it headless |
| `internal/importer` | Bank statements in PDF, CSV parsing, family accounts and transfers within the family, the shops notes name and their categories | Import Fyne (parsing runs off the UI goroutine), or write to the store |
| `internal/receipt` | What the QR code of a receipt says, the way from a camera's picture to its printed lines, the total and date in them | Import Fyne or C: the networks come to it as functions, so its tests need neither them nor a phone |
| `internal/ledger` | Storage, sync, crypto, rates, backups, amounts | Import Fyne |
| `internal/samples`, `cmd/samples` | Made-up bank statements and CSV files. The PDF import tests build their fixtures from them, and `task samples` writes them out for trying imports by hand | Be linked into `cmd/greedster`, or hold real statements' data |

`task arch` (go-arch-lint, `.go-arch-lint.yml`) fails the build when a layer reaches across these lines.

## Data model

### Cells

All synced data is one SQLite table of cells:

```
cells(entity, field, value, ts, device)   PRIMARY KEY (entity, field)
```

- `ts` is Unix milliseconds of the last write. `device` (`d` in `Cell` JSON, unchanged) is the write session that wrote it: a random ID minted on every `Open` and stored nowhere, so even a copy of the database stamps its writes differently from the original. It no longer says which device a write came from; who created an entry is in its `author` field.
- A cell is a last-writer-wins register. The write with the greater `(ts, device)` pair wins, so all devices pick the same winner without talking to each other.
- Two people who edit different fields of one entry both keep their edits: the conflict unit is a field, not an entry. A save writes only the fields changed in the form, so an edit that syncs in while the form is open survives too.
- Amount and currency, kind and category are pairs: an edit or a restore of one writes the other under the same timestamp, so two edits never merge into a new amount in an old currency. A category rename writes both cells under one timestamp too.
- Rows are only ever upserted, through one SQL statement (`upsertSQL`) that keeps the newer write.

| Entity | Fields | Written by |
|---|---|---|
| Entry ID (base32) | `kind`, `date`, `category`, `amount`, `currency`, `note`, `author`, `deleted`, `series`, `checked`, `statement`, `bank`, `match/<payment ID>`, `undone` | Entry form, import, restore, "Deleted entries", monthly entries, category rename, filing by shop; a sync, for a matched payment no entry stands for |
| `repeat/<series>` | `day`: day of the month, empty once stopped; `from`: month (`2006-01`) of the entry a stopped series was ticked again on, absent in one never stopped | Entry form |
| `rates/<date>` | One field per currency: units per 1 USD in force that day, `0` where the source has none within a week before | Rate fetcher |
| `device/<device ID>` | `name`: who uses the device, `seen`: the last day it synced | Sync, by the device itself |
| `family/accounts` | Account number → holder's name | PDF import |
| `family/transfers` | Entry ID → payment between family accounts | PDF import |
| `icons` | Category of the family's own, as stored → name of the icon chosen for it, empty once set back to its first letter | "Edit" on "Totals", category rename |
| `settings` | `name`: the family's name, shown on every device in it; `main`: the main currency its totals count in, RUB while unset or malformed. A version from before the field ignores it, passes it on and keeps showing ₽ | Settings, new family form |
| `goals` | Month a savings goal was picked in → a whole percent of income, 1 to 100. It holds until the month of the next one, so a new goal leaves the hamsters of past months alone; 20 before the first, frozen too, or the past of a family that picked none would be judged anew. A malformed percent or month counts as not picked. A version from before the entity passes it on, and its hamster goes by 20 | Settings |

Encodings are frozen, because old versions keep and forward cells they do not understand:

- Money is `int64` minor units (kopecks, cents). Floats appear only in converted report totals.
- Dates are `"2006-01-02"` strings without a time zone, so every device files an entry under the same month.
- Preset categories are stored in Russian on every device and only displayed translated, so totals never split by language. The family's own read as stored in either language, on screen and in CSV (`categoryName` in `internal/ui/i18n.go`), even if the interface has the same word.
- Icon names (`ownIcons` in `internal/ui/icons.go`) are added, never renamed or dropped. A device that lacks one shows the category's first letter and leaves the cell as it is.
- Custom categories are free strings in the `category` cell. Renaming one rewrites `kind` and `category` together on every live entry of that kind under the old name, in every month; a name already in use merges the two categories. A rename touches only the entries its device holds: one added under the old name on another device and synced later keeps that name, a monthly series goes on under it if such an entry is its latest, and two devices that merge two categories in opposite directions before a sync swap them. Repeating the rename mends all three. The icon goes along to a name no live entry goes by, one above the cell it replaces or at the timestamp of an import (`generatedTS`) where there is none, so an icon someone picks for that name wins. A version before icons renames without it: the category shows its letter until someone picks one again. The rename starts from "Totals", which lists a category without a rate too, by its sums as entered. CSV import folds custom categories into the family's only after row IDs are derived from the fields as read (`ledger.FillImportIDs`): IDs must not depend on what this device's store holds, or the same file would get other IDs after a rename or on another device and importing it again would duplicate entries.
- `checked=import` marks an entry a PDF statement created; only such entries may be deleted when a later statement shows they are transfers within the family, while an entry without the field is never deleted by an import.
- `statement` = `<statement entry's ID> <date> <kind> <amount> <currency>` says which statement entry an entry stands for and what of it that confirmed. An imported entry names itself. The entry is confirmed (`✓` in the list) while its own date, kind, amount and currency are still those: an edit ends that without writing the field, so one made by an older version or synced later does too. The ID stays after an edit, so the statement's next import neither adds the payment nor touches the entry again. A delete blanks it with the rest: the payment of a deleted typed entry comes back with the next import, that of an imported one that a person deleted does not, as its ID is taken. A restore of a backup from before the match blanks it too. An entry under a revived ID still names the payment's own ID. An entry imported before the field existed (`checked=import` alone) is confirmed while its ID still follows from its date, sum and note.
- `bank` = the note as the bank's statement gave it, written once a person's own words replace it on an entry with `checked=import` (`Store.Update`). An entry whose note is still the bank's has no such field. The entry's ID follows from that note, so every device writes the same value, and a person's words are never taken for the bank's (`Entry.NoteAsRead`). It is shown nowhere: a payment is known by it when entries are filed (`importer.AsPrinted`). An entry typed by hand has no such field either: the note of the payment it was matched with is read from its `match/<payment ID>`, also once a person has changed the entry's amount or date. Where a version without the field or a CSV file lost it, the next import of the same statement brings it back with `generatedTS` (`Store.KeepNotes`). A duplicate or a monthly entry made from it does not take it along.
- `match/<payment ID>` on a typed entry keeps the payment it was matched with whole, as the JSON of the fields an import would write for it. `statement` alone cannot: a match with another payment made on another device replaces it. One field per payment, so two matches do not. It is a field of the entry, not an entity of its own, because a delete blanks every field its device holds, in any version: one that is still there on a deleted entry tells of a match unknown to the person who deleted it. A restore on a version without this field is the exception: it undoes the match but leaves the field, so the payment comes in after the next sync.
- `undone` = `1` says that a restore deleted the entry as added since its backup, so no person chose to be without it. `Store.Restore` writes it together with `deleted=1`, under the same timestamp and write session, on exactly the live entries it takes away. It counts only while none of the entry's `kind`, `date`, `amount` and `currency` is blank: a delete a person makes on another device, before the restore or after it, blanks them, and the entry is theirs. The name, the value and that rule are frozen. An older version keeps the field and passes it on, but takes the entry for deleted by a person, and its own restores leave no mark: such payments do not load again. It also blanks the `match/<payment ID>` of a payment marked so, so if that match is lost to a delete, the payment waits for the next import. One limit: a second restore on a device apart from the others may overwrite the blanks that a person's delete left. Say Papa's restore took a payment away, and Mama loads its statement again and deletes the payment by hand. Papa, not having heard, undoes the restore, which writes that entry whole under a later timestamp, and restores once more, which marks it. After the sync the delete passes for the restore's, and the payment comes back with the next import of its statement.

### Delete

A delete writes `deleted=1` and blanks every other field of the entry. What a match says of a deleted entry elsewhere goes too (`Store.forget`, on a delete and on a merge): a payment deleted by a person in the `match/<ID>` of the entry it was matched with, and a `statement` or `bank` that reached an entry a person deleted before. An entry a restore deleted keeps both, as it keeps its other fields: a CSV file loaded later is told by its `statement` that a row is a payment. An older version in the family blanks both, so update every device. Every read filters out entities whose `deleted` cell holds `1` now. An edit from an open form after its delete synced in is refused (`Store.Update` returns `ErrDeleted`) even with no field changed, so the deleted entry's cells stay blank. That cell is last-writer-wins like any other, so the tombstone wins over concurrent edits only because no version writes `deleted` with any value but `1`: a `deleted` cell with another value and a newer timestamp, from a buggy version or a future undelete, would bring the entry back on every device. `deleted` is frozen as a one-way flag; there is no undelete, and a restore or "Deleted entries" brings an entry back under a new ID (see [Families, backups and restore](#families-backups-and-restore)).

### Timestamps

`nextTS` gives each local write a timestamp above every one the device has seen, so a peer with a fast clock cannot shadow newer local edits. It follows the wall clock, but never more than 30 days (`maxAhead`) past the newest timestamp seen. `Merge` takes any cell up to `maxTS`, 1e15 ms or about the year 33658, and refuses one above it for good. That stops a poisoned cell near `MaxInt64` from freezing the family's sync, and as the ceiling is the same for every device whatever its clock, all of a family answer alike about a cell. So after a clock ran far ahead for a day, a new device and one that was off that day still get every entry in one sync. A device on an older version takes cells only up to 30 days past its own clock and newest timestamp, until it is updated. Once a family's timestamps are ahead of the clock, each write goes one above the newest seen, so of two offline edits of one field the one from the device with more writes wins, not the later one, and a device that has not seen those timestamps yet always loses. A device that joins with a clock years ahead does not take the family there: until it has seen a timestamp that went by a clock, it stamps its own mark one above the newest it holds (`markSeen`). An entry it adds before its first sync, or a family name typed when joining, does go by its clock. In a ledger that holds a cell at `maxTS`, a write that needs a higher timestamp returns an error instead of getting lost. Imported entries and the monthly entries the app adds (below) are an exception: they are stamped `ts = 1` (`generatedTS`), so an edit a person makes on any device beats them, even one made before another device imports the same file. A category rename stamps kind and category one above the cells it replaces: it beats what its device saw and yields to an edit of the pair another device made meanwhile, as that person chose the entry's category and the rename never saw it. A match with a statement stamps the amount, currency, `statement` and `match/<payment ID>` the same way. A category the app gives an imported entry later (`Store.FileImported`) goes one above the one it replaces, and never reaches 1000 (`chosenTS`), the least a rename stamps: so a rename beats the app's choice, and an edit of one entry beats both. A restore puts back a category nobody chose, neither in the backup nor since, the same way, so the entry goes on following the family's choices. What another device did to that category unknown to the restore, a person's edit or the app's own filing, then beats it. A device that has seen nothing but imported and monthly entries goes by its clock alone, as 30 days past `ts = 1` is still 1970.

### Monthly entries

Ticking the repeat box in an entry's form ("Repeat monthly on the 16th", the day of its date; a series names its own day) starts a series: the entry's `series` field gets the entry's own ID, and the rule `repeat/<series>` gets the day of its date. The rule is an entity of its own, so deleting any entry of the series, the first one included, does not end it.

Every hour, and right after the tick, each device adds the months due by today that it has not seen: each a copy of the series' latest entry before that month, dated on the rule's day, or on the month's last day if the month is shorter. Missed months come at once, one year back at most, so a mistyped year does not fill the ledger. Every month is filled on its own, not only those after the series' latest entry: entries a device with its clock ahead added for months to come (an older version, which goes by its own clock) leave no month of the present out. A run that fails shows in the dock with its reason until one works, the hourly one or a tick's.

"Today" is the rate source's, not the device's: every answer of the rate source carries its time in the `Date` header, and the device asks for it (a `HEAD` request) before each hourly run. The time is kept with the device's monotonic clock, so a wall clock set ahead or behind changes nothing, and a device that went offline still counts the days. A device that has not reached the source since it started adds no monthly entries until it does; any other device of the family may add them meanwhile.

- A month's entry has the same ID on every device (a hash of the series and the month). Two devices that add it offline add one entry, and a deleted month is never added again, whether a person or a restore deleted it: `Store.Repeat` skips every ID the ledger ever held. Else a restore of a backup where the series was stopped would undo itself within the hour.
- A monthly entry's cells are stamped `ts = 1`, not by `nextTS` (pinned in `protocol_test.go`). An edit a person makes on any device beats them. Two devices that add one month stamp it with different write sessions, so the greater session wins every cell and the family keeps one device's version whole. If one of them had not yet seen an edit of the month before, the version kept may carry the sum from before that edit: both were right for what their device knew, the edit itself stays, and a person's edit of the monthly entry beats both.
- Unticking in any entry of the series blanks the rule, which stops it on every device. Ticking any entry of it again goes on with the same series, on the day of that entry's date, so a month already there stays one. An entry without a series starts a new one.
- The rule's `from` keeps the months the repeat was off empty: `Store.Repeat` adds none up to and including it, so none before the entry the series was ticked again on and no second one for that entry's month. `Store.SetRepeat` writes it in one write with `day`, only when the rule goes from stopped to running. Saving entries of a running series, moving or deleting that entry and a restore all leave it as it is. So an entry ticked again under a date months ahead by mistake holds the series back until that month even once its date is corrected; unticking and ticking it again puts that right. A new series has no `from`: its oldest entry says where it starts, also after its date is corrected. An older version does not know the field: it fills the gap as before, and what it adds syncs to the family like any other entry.
- A restore leaves the months the app added since the backup if the series runs in that backup, by the backup's own rule: the app would add them to it too, and as `Store.Repeat` skips a month once deleted, nothing would fill the hole. Each gets the fields the app would give it from the backup's entries (`months`, which `Store.Repeat` uses too), so what was done to it since is undone like any edit. Only months this ledger has seen: one that is here stays, and one an earlier restore took away comes back under its next revived ID, so a wrong backup restored before the right one costs nothing (`monthAt`). Like other entries added since go those of a series that is stopped in the backup or not in it, and one that stands for a payment, as that comes back with its statement and would count beside the month: until then the month is missing. If that payment cannot come back, since a person deleted its own entry, the month stays. A month a person deleted stays deleted.
- A restore leaves the rules alone, like other entities that are not entries, and so does bringing a deleted entry back. So a series started again after the backup goes on with the next month. A series whose entries were all deleted while its rule stands rests until one of them is back; the months missed since are then added, one year back at most, and the deleted ones stay deleted.

### Copies of a database

Two IDs, two jobs. `meta.device_id` is stable for the life of a database file and keys only the device registry (`device/<id>` cells); it never stamps a cell. The `device` column is a write session minted per `Open`, so a copy of the database on another device — a moved laptop, a restored system backup, a daily backup put in place, a phone-to-phone transfer — stamps its writes differently from the original from the first write: equal timestamps break by write session, never by a shared ID, and nothing is ever restamped. The session also tells one family's ledgers from another's (`Store.Apart`), so it must stay random.

The registry key is the one thing a copy still shares, and `Merge` detects a copy narrowly: a `seen` cell of the device's own `device/<id>` that wins its upsert means another device wrote our entry, so this device takes a new stable ID in the same transaction. Only `seen` is checked, because `name` and `seen` carry separate stamps: checking every field could rotate both copies and leave a ghost entry nobody writes again. With `seen` alone, exactly the copy holding the older `(ts, device)` rotates and the other keeps the ID. The registry then holds exactly the two devices, and `Devices()` excludes only the reader's own current ID.

### Device-local settings

Each ledger's `meta` table holds what never syncs: `device_id`, `name` (who signs entries in that family), `family` (the family's code), `joined` (`1` if the device came into the family by its code), `currency` (of the entry last saved here, for the next one), `left` (the day the device left the family), `gone` (the day from which a family left may be deleted, by the rate source's clock), `quarter` (the first month of the quarter whose card was closed on "Entries"), `was` (the LAN keys of codes this device replaced in the last 7 days, a `hex-key day` line each; older lines are dropped when read). On Windows `family` and `was` are sealed (see [Other safeguards](#other-safeguards)). What belongs to the device whatever family is on screen sits in `device.db` beside the ledgers: `lang`, `week` (`monday` or `sunday`, the day weeks start on), `theme` (`light` or `dark`; empty for the system's), `lock` (`on` if the app opens only for the phone's owner), `peers`, `open` (the family on screen last), `tips` (the keys of the tips closed, separated by spaces; of a new version, its number), `release` (the latest version the app heard of), `asked` (the day it asked), `heard` (the last day the rate source told while a family left was waiting to go). Anything that must reach other devices is a cell.

### Reading

Entries are assembled from their cells on read. An entry whose kind is neither `expense` nor `income` (a kind a newer version added would otherwise count as an expense), an ID that is not base32, a date not in `2006-01-02` form, a currency that is not three capital letters, or an amount outside `1 … 99 999 999 999 999` minor units, is hidden rather than shown in part. The currency is checked by form, not against the list, so entries in a currency a newer version added still show, converted once that version's rates arrive by sync, and the entry form offers that currency beside its own, so an edit of the note keeps it. Rates outside `1e-4 … 1e7` per USD count as missing.

## Sync

### Discovery

```mermaid
sequenceDiagram
    participant A as Device A
    participant LAN as Subnet broadcast
    participant B as Device B
    loop every 10 s, and at once after a change or a return to the app
        A->>LAN: UDP 47231 "greedster/4"
        LAN->>B: announcement
    end
    Note over B: source on one of B's subnets?<br/>not already syncing with A?<br/>fewer than 8 syncs running?
    B->>A: HTTP POST :47231/v4/sync (print of B's root)
    Note over A: header commitment matches one of A's family keys?<br/>else 403 without reading the body,<br/>with a farewell if A moved on from that family lately
    alt same print
        A-->>B: 200 (nothing)
    else prints differ
        A-->>B: 200 (A's root and its 256 children)
        B->>A: POST /v4/sync (B's cells under the children that differ)
        A->>A: merge them into that family
        A-->>B: 200 (A's cells under those children)
        B->>B: merge A's cells
    end
```

- Each device broadcasts to the directed broadcast address of every IPv4 interface, because Windows sends `255.255.255.255` out of one interface only.
- Both sides of discovery need the list of the device's own networks. Go's `net.Interfaces` fails in an app on Android 11 and later, so there the list comes from the older `SIOCGIFCONF` request (`nets_linux.go`). A device that still cannot tell its networks says so in the status and syncs only with typed addresses.
- An announcement counts only from an address on one of the device's own subnets. Broadcast never crosses a router, so anything else is spoofed.
- An announcement carries no device ID: a stable ID in the clear would let anyone follow the device. A device skips its own broadcast by source address, not by ID, because a copy of its database shares the ID. Older versions append their ID; it is ignored.
- A device on another version of the app is reported, not ignored: an announcement naming another `greedster/N`, a request to another `/vN/sync`, or a 404 from a peer's `/v4/sync` reads as `ErrOtherVersion`, and the status says so. Two versions that ignored each other would look like no one around while the family drifted apart.
- At the start of each sync a device writes its own `device/<ID>` cells (its name and today's date) once a day, before sealing, so the peer gets them in the same exchange. The cells spread like any other, so every device knows when it last heard of each family device, even through devices in between.
- A device may keep the books of several families, one `Node` each, behind one `LAN`: one port, one announcement. Each sync carries one family's cells, so a device syncs every family with each peer, and the peer picks the family by the key commitment in the header. A peer in some of the families turns the others away with 403; only a peer in none of them is reported as another family, unless it said why (a farewell, below). A farewell for a new code is reported even when other families synced: that family is cut off from the peer. A family that fails to sync is reported after the others synced; only a device out of reach ends the round at once, as each family would wait for the same timeout. Several families need nothing new in the protocol: a device that keeps one family refuses the others.
- One sync updates both sides: each merges the other's cells. Since both devices answer each other's announcements, one working direction is enough. A device whose firewall drops inbound traffic still syncs by reaching out to a typed address.
- A change the user makes to the family's entries (a save, delete, import, restore or renamed category) and a return to the app do not wait for the next turn: the device announces itself and syncs with typed addresses at once (`LAN.SyncNow`). A phone is often put away seconds after a save, and Android then freezes the app.
- Where broadcast does not arrive, the user types peers' IP addresses or computer names in settings. The device syncs with them every 10 s as well, every family with every address. Each address syncs on its own, one sync at a time, so a phone that takes the connection and stays silent, as with the app in the background, holds up no other device. A saved list is tried at once, and a sync still under way with an address taken off it reports nothing.
- Syncs with typed addresses need no port of the device's own. While another program holds port 47231 (a second copy of the app), they go on, the status says the port is unavailable, and `Run` tries for the port again every 10 s, so the device serves and discovers once it is free, without a restart.
- A sync sends only what differs. For sync a family's cells form a tree: the root holds every cell, and its 256 children hold the cells whose `sha256(entity)` starts with that byte, so an entry's cells share a child. A node's print is `sha256(sum ‖ count)[:16]`, where `sum` adds the sha256 of each cell, length-prefixed parts and ts, mod 2^256. The sum does not depend on order, and a cell can be added or taken out of it without reading the others. Devices with the same cells exchange one step of about 240 bytes; one new entry costs two steps of a few KB. The children are kept in memory until a transaction changes cells, a second Greedster's on the same folder included. Then the next sync reads every cell again: with 260 000 cells (37 500 entries) one change took 0.7 s to sync over loopback and sent 16 KB.
- The tree can grow without a new protocol. A step names nodes by hex prefix of `sha256(entity)`; this version answers prints of the root only, so a later one that asks for deeper prints and gets no answer sends such a node whole.

### Payload and limits

```
sync step = sealBox(lanKey, "lan", deflate(JSON({"p": prints by node, "s": nodes sent whole, "c": []Cell})))
farewell  = sealBox(old lanKey, "lan farewell", "code" | "left")    the body of a 403
family file = fileHead ‖ sealBox(fileKey, fileHead, deflate(JSON({"c": every Cell})))    fileHead = "greedster-file/1\n"
```

The HKDF labels keep their `greedster/3` names: greedster/4 changed what a sync sends, not the keys or the box. A family file has a head with its own version, not `magic`: it may be the only copy of a ledger, so every later version must read version 1 whatever a sync sends by then. The file lies in chats and mail, so it has a key of its own. Under the LAN key anyone holding it could post it to the devices on a LAN and tell the family's by their answer.

| Limit | Value | Why |
|---|---|---|
| Concurrent syncs, each direction; those the device starts with typed addresses do not count | 8 | A family has a handful of devices. A request counts once its header proves the family's key, so strangers who connect and stay silent take no place |
| Body, compressed and inflated | 64 MiB | A buggy family device cannot exhaust memory. Past it the sync fails with 413 (`ErrTooBig`) and says so, never cut short |
| Dial timeout, request timeout | 5 s, 30 s | An unreachable device does not hold up the others |
| Redirects, proxies | none | A stranger answering a sync cannot point the client elsewhere |
| Family file | Same box and 64 MiB body limit as a sync step | A copy that cannot be read back is never written: a ledger past the limit fails before the save picker can overwrite an older file |
| Answering a sync, read and write | 1 min, 2 min | A peer that stops sending or reading cannot hold a sync slot |
| The app's exit, waiting for peers | 2 s (`exitGrace`) | A step of a sync under way can finish, and the next sync makes up for the rest. A peer that stays silent does not hold up the exit: its connection is closed. A merge under way always finishes. The same when the network fails under the server |

Only a wrong key answers 403. A payload that does not parse answers 400, so nobody is sent retyping a code that was right.

A 403 cannot say whose device refused: a stranger has no identity but its address, and a router gives that to someone else. So the device that moved on says why itself. For `QuietDays` (7) after it took a new family code (`was`) or left the family (`left`), it keeps that family's key in `Home.Formers`. After a new code it keeps the old LAN key, not the old code: the key serves the LAN only, and no other key derives from it. Every device that takes the new code keeps the old key, so a device left on the old code hears it from whichever one it reaches. The user is not asked: a device shut out by a new code hears only that the code changed, which it would see anyway as its sync stops, and it stays in the quiet line below like any device given up. A request whose header is sealed for such a key still gets 403 without its body being read, but with a farewell sealed under that key: `code` or `left`, one length, so its size tells an onlooker nothing. Only a device holding that key opens it (`Farewell`: `NewCode`, `Left`). The device that moved reports the request as `OldCode` (after a new code) or as a neighbour (after leaving). Any other 403, from strangers and from versions before, reads as `ErrOtherFamily`. Old versions ignore the body. Every greedster/4 release sends and reads farewells: they came before the first one. Keeping the old key a week gives nothing new: the device held it, and its ledger keeps the family's cells anyway.

### Exchange rates

Every 10 minutes, after each save or import, and on a return to the app (see [Concurrency](#concurrency)), the device lists entry dates that lack the main currency's rate or the rate of an entry's currency from its own list (from 2024-03-06, not in the future) and fetches them from the currency API on jsDelivr. With USD as the main currency, or one only a newer version knows, it looks for the RUB rate instead: it fetches no rate of those, so the date would be asked for again for ever. Rates are stored as `rates/<date>` cells, so one online device fetches them for the whole family. The rate of a date is the one in force that day, as banks have it over a weekend: the source's own, or, for a day the source skipped (it has skipped a few since 2024) or a currency it left out, its last before, up to 7 days earlier. A day counts as skipped once the source has published a later one; until then it is asked again. The source never changes a published day, so the answer is final, and a currency with no rate in that week is stored as `0`: every version reads that as no rate and stops asking for the date. Only an answer without a single sane rate is dropped and asked again. One pass runs at a time per family, one request per date at a time: a save or import during a pass folds into one more pass after it, which asks only for the dates still missing, so a burst of saves after importing years of entries does not ask for them again. Totals convert each entry to USD and the main currency at the rate of its own date. An entry in the main currency is exact in it without a rate, so it counts there at once and only its USD waits (`Totals.MissingUSD`); any other entry whose date has no rate yet waits for both (`Totals.Missing`). Until then the sums in the main currency and in $ add up different sets of entries, so the line under the header counts what each leaves out. The source has nothing before 2024-03-06 (`RatesFrom`), so entries from then count only if they are in the main currency. When a family switches from RUB, its older rouble entries drop out of the totals until it switches back: a sum at the rate of another year would look exact. The app says that there are no such rates rather than that they are still to load, and "Trends" says how many such entries the years it shows leave out. Only the hamster and the search by amount take those left out of both at the last sane rate out before their date (`Totals.Guess`, `Worth.Guess`), at any age: a mood and a filter, not a sum on screen.

## Security

### Threats in scope

- Another family, or any stranger, on the same LAN.
- A family device with a broken clock or a bug that sends absurd values.
- Copies of the database in backups and system backups.
- The family code leaking through the screen or the clipboard.
- Someone handed an unlocked phone, or who picked one up, but does not know its PIN.

Out of scope: malware, someone who knows the phone's PIN, or another person at an unlocked session of a computer. The ledger sits in the clear on disk, like any local app's data, and on Linux and Android so does the family code.

### Family code

```mermaid
flowchart LR
    code["Family code<br/>56 base32 letters"] --> root["root: 256 random bits<br/>+ 24-bit checksum"]
    root -->|"HKDF-SHA256<br/>'greedster/3 lan'"| lan["LAN key"]
    root -->|"HKDF-SHA256<br/>'greedster-file/1'"| file["file key"]
    lan & file -->|"HKDF-SHA256, random salt<br/>'greedster/3 box'"| box["per-box AES-256 key<br/>+ key commitment"]
```

- The first device of a family generates the code; the others get it typed or pasted, and a phone reads it from a QR code on another device's screen. It is a random secret, never a human password, so guessing it is hopeless even for someone who keeps the ciphertext forever.
- Every use of the code gets its own HKDF label, so one key reveals nothing about another.

### Sealed box

```
box = version ‖ salt ‖ commitment ‖ nonce ‖ AES-256-GCM(Padmé(plain), aad = version ‖ salt ‖ commitment ‖ context)
```

- Each box derives its own AES key and key commitment from a random 256-bit salt, as the AWS Encryption SDK does. There is no nonce budget to track, and a box opens under one key only.
- The 65-byte header proves the key. A server checks it before reading the body, so a stranger's request costs nothing.
- Padmé padding hides the exact payload size: under 12% overhead.
- A replayed sync body is harmless: merging old cells changes nothing.

### Other safeguards

- Backups have the family code and the old keys in `was` wiped, so one that travels in a system backup opens nothing.
- On Windows the family code and the old keys in `was` are sealed for the user's account by DPAPI (`seal.go`). A database taken off the computer, as in a system backup or on a disk without encryption, still shows its entries but does not let its finder sync with the family. The sealed text takes the place of the clear one in the same row of `meta`, so one write changes it whole, and there is no second store to fall out of step with. It is read back before the clear one goes: a seal that fails leaves the code in the clear. A ledger of an older version is sealed when it is opened.
- A seal does not open on another computer or account, nor once Windows has dropped the account's keys (`ErrCodeLost`). All families of the device lose theirs at once then. The app says so at each start and opens on the entries, not on the first-run settings: those cannot be closed and do not say whose code they want. The code typed in again in the family's settings puts it right. The seal stays until then, as it may open again, so nothing makes a new code unasked.
- Beside the seal the last four letters of the code stay in the clear. They are of its checksum alone, and on screen they name a family that has no name. By them (`Store.HasCode`) a family takes its own code again without a question, another family's settings refuse it by name, and `Home.Add` finds its ledger. A code the device does not know asks whose it is before it takes the entries. One other code in a million passes for the lost one.
- A seal helps no file copied before it: an older system backup, or a damaged database set aside, may hold the code in the clear. Only a new family code closes those, so a family needs one before its sync leaves the LAN.
- On Android `allowBackup` is off, so the database, with the family code in the clear, stays out of Google's cloud backup. Phones of some makers still copy it when a new phone is set up from the old one next to it. That is left as it is: the code stays with the same person, the entries move along, and the copy signs its writes as a device of its own (see "Copies of a database").
- Settings show the code masked, and its QR code only when asked. On a computer a copied code leaves the clipboard after a minute. A phone has no copy button but the system's share sheet (`ui.Share`): off the screen Android stops the app and keeps the clipboard from it, so nothing would take a copied code back out. The sheet has a "Copy" of its own. A code copied by that stays until something else is copied, or for the hour after which newer Android clears the clipboard itself; one sent by a messenger stays in its chat. A phone with a screen lock asks for its owner before it shows the code or its QR code, or shares it (`owner.go`), whatever the settings: the code opens the family for good, on any device. What is shown goes out of sight once the app leaves the screen.
- A code that someone else may know takes the phone's owner on its way in too: another code for the family, joining one by a code, on the first run as well, and coming back to a family left. Otherwise a stranger could carry the entries by CSV into a family of their own under the same name, and go on getting what is entered there. A new family needs no question, as its code shows to the owner alone, and neither does leaving one. So a stranger with an unlocked phone and no app lock reads the entries that are there, and gets none of the later ones. Two ways stay open: software of the stranger's own on the phone, and a family back from a backup without its code, whose first-run form asks for it at once.
- The app lock (`lock.go`) is off until someone turns it on or the device's settings are lost, and only on Android. The phone itself asks for the finger, a face it trusts or its own PIN; the app has no PIN of its own, so there is none to forget or to guess. It asks at a start and after a minute off the screen, and keeps the app's picture out of the list of recent apps. It guards the screen, not the file: a key in Android's keystore that asks for the owner is lost for good once the screen lock is taken off, and with it the entries of a family on one device. A phone whose screen lock is gone opens the app unasked, or its family could not get in.
- Deleted notes and wiped codes are zeroed in the file (`secure_delete`).
- A backup offered for restore is opened read-only, integrity-checked, with `trusted_schema = OFF`, and only if `cells` is a real table.
- CSV export escapes leading formula characters, so a spreadsheet never runs a note as a formula. IDs, dates and currencies reach it only in their checked forms (see Reading).

## Import and export

```mermaid
flowchart LR
    file["Picked file: read off the UI goroutine,<br/>behind a progress dialog with Cancel"] --> family{"starts with greedster-file/?"}
    family -->|yes| famfile["LAN.LoadFile off the UI goroutine,<br/>behind a progress dialog: check version,<br/>pick the family by header, open box, merge"]
    famfile -->|"ok"| famdone["count the entries updated"]
    famfile -->|"other family, damaged,<br/>too big, newer version"| famerr["report error;<br/>no cells merged"]
    family -->|no| sniff{"starts with %PDF-?"}
    sniff -->|yes| pdf["importer.ParsePDF off the UI goroutine,<br/>behind a progress dialog: find the bank,<br/>read rows, check totals"]
    pdf -->|"locked"| pw["ask for the password<br/>(never stored)"]
    pw --> pdf
    pdf --> kin["leave out transfers<br/>within the family"]
    kin --> typed["importer.Check: match the rest<br/>with entries typed by hand"]
    sniff -->|no| csv["importer.ParseCSV on the UI goroutine:<br/>UTF-8 only, columns in Russian or English"]
    typed --> shops["file shops as<br/>the family did before"]
    shops --> confirm["confirm counts"]
    csv --> confirm
    confirm --> import["Store.ImportStatement:<br/>skip what is here or<br/>a person deleted,<br/>confirm the matched entries"]
```

- `Node.File` writes a family file and opens it again before the save picker shows: a ledger too big to load (`ErrTooBig`) fails while the older file is still whole. It marks the device seen only in a family with other devices: the mark of an only device, loaded after that device is lost, would pass for one that still keeps the entries.
- `LAN.LoadFile` merges a file into the family its box is sealed for, not the one on screen, without a question: the cells merge as a sync's do.
- An imported row without an ID gets one derived from its content (`FillImportIDs`), so importing the same file twice adds nothing, and never revives an entry a person deleted. What a restore took away it adds again (see [Families, backups and restore](#families-backups-and-restore)). Two devices that import one file before they sync get the same entries, and the edits made on either survive (`ts = 1`, see [Timestamps](#timestamps)).
- A bank statement must add up to its own printed totals, or nothing is imported; Halva prints none, so its own money at the period's start and end must differ by the entries. A layout read wrong fails instead of filing wrong entries.
- Supported banks are a table in `internal/importer/pdf.go` (`banks`), each with a pattern (`shop`) for the shop or company a payment's note names. An entry does not store its bank, so every pattern is tried on a note.
- A statement checks the entries typed by hand; it never deletes one (`importer.Check`). Of the same kind and currency, it matches first the same day and amount, then the same amount within 3 days, then an amount within 10% within 3 days. The last two only match where neither side fits another: a payment that is there twice shows, a wrong match loses one without a word. The matched entry takes the statement's amount and keeps its own date, category and note; the payment itself is not imported. Entries from other statements never match, so equal fares paid from two accounts on one day both stay.
- A match writes the amount, the currency, `statement` and `match/<payment ID>` one above the timestamps they replace, as a category rename does: an amount a person edits on another device meanwhile wins. Payments and matches go in as one transaction, which looks at the matched entry again: edited, deleted or matched while the question was open, it is left alone and the payment is added. When one device matched a payment and another imported it before they synced, both entries stay, and the next import of that statement counts them as possibly entered twice. The app does not delete the imported one by itself: its ID would stay taken, so if a sync deleted the typed one meanwhile, the payment could never come back.
- A payment is money that moved, whatever became of the typed entry it was matched with. When a merge brings a delete, a match or a `statement`, the device adds the payments kept in `match/<payment ID>` that no live entry stands for (`Store.addLost`), as an import would, with `generatedTS`. Every device does it for itself and writes the same cells. What a person left out knowingly stays out: a delete made after the match blanks the field, a restore of a backup from before the match does too, and a payment that came in and was deleted has its ID taken.
- Payments between family members are neither income nor expense. Statement holders and their accounts are synced as `family/accounts`; a later statement that reveals a new family member deletes earlier transfers to them after the user confirms.
- Export writes a CSV that a spreadsheet in the UI language opens as is. Its ID column holds the payment's own ID (`Entry.PaymentID`), not the one the entry got after a restore, so a ledger that never heard of that restore knows the payment by it. If a restore took the entry with a row's ID away, the row takes that entry's `statement` (`Store.ImportStatement`), so the statement's next import finds the payment there.
- A CSV that is not in UTF-8 is refused whole: JSON would turn its bytes into U+FFFD on the way to other devices, and two values of one cell would never settle.
- A file over 32 MiB is refused whole, never imported up to where a limit cut it. A PDF is refused before its words are built if its pages, letters or the time to count them pass the limits in `internal/importer/pdf.go`: gopdf caps each stream, not what a small file can unfold into.

### Filing by shop

`importer.WithCategories` files a statement entry nobody chose a category for. A wrong category filed silently is worse than `Прочее`, so it needs proof:

- A person's own choice for that shop or person comes first, then the chain's known preset (`shopHome`, by the shops in `internal/ui/topics.go`), then typed entries matched with its payments (`byMatches`). Where choices disagree or are too few, the entry goes to `Прочее`.
- Choices count per kind, and only if the amounts are alike: neither over 3 times the other, in one currency. So one gift does not take a year of groceries along.
- A transfer to a person needs two like choices, and stays in `Прочее` if a statement shows money from that person: a friend is paid for anything.
- What the app filed itself (`Store.AutoFiled`: from a statement, stamped below `chosenTS`) is no choice, or it would outvote the person who corrects one. Such entries follow later choices without a question (`saveEdit`, `fileImported`, `fileLeft` in `internal/ui/pdf.go`); an entry a person chose a category for never moves.
- At start `fileLeft` takes nothing out of any category but `Прочее`: two app versions that disagree would move an entry to and fro at every start.
- When a new preset takes over a chain, what the app filed before stays in the old one until the family moves one payment of that shop to the new one: then all go, of any amount. Any other choice moves none of them there. `cameFrom` in `topics.go` names the old preset; without it a search for `такси` would lose the rides under `Транспорт`.

The exact rules, case by case, are the tables of `TestShop` and `TestWithCategories*` in `internal/importer/pdf_test.go`.

## Families, backups and restore

All files live in the Fyne app storage folder, one folder per ledger ("family" in the UI), so a device keeps the books of several families:

```
<storage>/device.db                                         device settings: language, theme, peers, family open last, tips closed
<storage>/device.db.damaged                                 damaged settings set aside, the last ones only
<storage>/ledgers/<id>/greedster.db
<storage>/ledgers/<id>/backups/greedster-2026-12-15.db       daily backup
<storage>/ledgers/<id>/backups/undo-2026-12-15-153000.db     state right before a restore
<storage>/ledgers/<id>/damaged-2026-12-15-153000.db          a damaged database set aside, with SQLite's files beside it
```

- **Home.** `OpenHome` opens `device.db` and every ledger folder; each ledger the device is in gets a `Node` on the one `LAN` and its own daily backup and monthly entries. A device in none gets a blank ledger (no code, no cells) for its first-run settings. A ledger whose database went missing or empty is not blank while its folder holds anything else: it stays listed, and its backups can be restored. One that does not open holds up none of the others (`Home.Failed`): its folder stays as it is, and every start tries it again. With no other ledger to open, the window shows only the reason: first-run settings would read as everything lost. With `device.db` damaged or empty the ledgers open all the same, as it holds no entries: the start makes a new one and says so, and the phone's lock is on in it from its first write, as nobody knows whether it was (`Home.SettingsLost`). With the damaged one set aside and no new one yet, a start was cut short, and the next one does the same.
- **Bringing back a damaged family.** Only for a database that SQLite calls damaged: one that is locked, out of reach or without room may be whole. Each start runs `PRAGMA integrity_check` on every ledger the device is in (`Home.load`); damage found so counts only if there is a backup to come back from. `quick_check` takes half the time or less, but a changed digit of a sum is whole to it, and no sync mends one: the cell keeps its timestamp and device.
  - The backup offered is the whole one that holds the family's newest state (`FailedLedger.LastBackup`), by its cells' timestamps: its name is only what the clock said.
  - `FailedLedger.Ready` merges into the backup what can still be read of the damaged database (`rescue`), as a sync would.
  - `Home.BringBack` then swaps the files by renames. If a step fails, the files go back; after a crash the next start finishes or undoes the swap (`finishSwap`). The damaged file stays until the device leaves the family.
  - Backups hold no code, so `BringBack` takes it from the damaged database (`codeIn`) into the backup before the swap: one changed byte must not shut a family on one device out of its own code. The checksum in the code tells a whole one. With none, or if another ledger here has taken it since, or for a family the device left, the settings ask for it. Under its code the ledger is a [copy of a database](#copies-of-a-database) put in place, and gets what is newer from the family's other devices.
- **Adding a family.** `Home.Add` takes a code: the ledger that lost it takes it again, one left within `LeaveDays` comes back whole, otherwise the code goes into a ledger without one or a new folder. A ledger without a code whose folder holds backups takes it only as the device's only ledger: beside others it is what is left of a family that lost its database, and another family must not get its backups. The settings of a family refuse the code of another one here. Any other new code, typed into a family with entries, asks whether it is the same family (entries stay, synced under the new key) or another, which opens beside it: one family's ledger never goes to another. A family without a code takes one the device does not know unasked. The code of a family left lately never just moves to the ledger on screen: the one left could not come back then, and its entries would go after `LeaveDays`. Whether the two are one family is read from the entries where they show it (`Store.Apart`): a cell keeps the random ID of the write session that made it wherever a sync, a copy or a backup takes it, so two families that began apart have none in common, whatever statement both imported. A wrong answer would mix two families, and a sync makes that final. With entries and none in common the one left comes back whole beside the one on screen; so it does if that one is empty. With some in common, or with no entries in the one left, it is asked about. As the same family, the ledger on screen takes in its entries (`Store.Absorb`) and then its code, and the one left is deleted at once, backups and all, unless an entry is alive in it alone or it has files but no entries (`Store.Covers`). Two ledgers of one family that no sync has brought together have nothing in common either, and open side by side. To join them, or two families on purpose, forget the one left and type its code again: the device then does not know it and asks.
- **Leaving.** `Home.Leave` marks the ledger `left` with the day and stops syncing it; the folder, backups and all, is deleted at a start once 30 days (`LeaveDays`) have passed. They go by the rate source's clock, from its first answer after leaving (`WatchDay`, `Home.CountLeft`): by the device's own, one wrong date would delete a family at once, and an only device holds all there is of it. The time kept from an earlier answer does not start them: it stands still while a device sleeps, so it may be days behind. A device that does not reach the source keeps the family, and one that cannot delete the folder tries again at the next start. Until then it can come back whole (`Home.ComeBack`) or be deleted at once (`Home.Forget`). The confirmations warn when no other device of the family synced within 90 days, as the entries would then be gone for good.
- **Daily backup.** An hourly check takes a backup once a day while the app runs, if the ledger has any entries. The backup is written with `VACUUM INTO` to a temporary name, the family code, the old keys and the days of leaving are wiped from it, the file is fsynced and then renamed, so a dated name always points at a whole backup. `VACUUM INTO` copies damage as it is, so the indexes of the backup are built anew and it is checked before the rename. A damaged database gets none while there is a backup to come back from: the new one would pass for whole with the damage in it. A try that fails shows in the dock with its reason until one works. Retention: the 7 newest days plus, of the backups before them, the first of each of the 12 newest months. It counts backups, not days back from the clock, so a clock that ran ahead takes no month away. Of the undo backups, the 3 newest always stay, plus any younger than 30 days.
- **Restore.** A restore turns the whole family's entries back into those of a backup. It writes the difference as new edits under a fresh timestamp, a category nobody chose aside (see [Timestamps](#timestamps)), so it syncs to every device like any other edit. Entries added since get deleted, but for months the app itself added to a series (see [Monthly entries](#monthly-entries)), changed fields get their old values, deleted entries come back under new IDs: `revived(id)` = base32 of the first 16 bytes of sha256("revived " + id), and revived of that while it is deleted too. Every device derives the same ID, so two devices that restore one backup bring an entry back once. A backup brings back only entries this version would show: anyone can drop a file into the backups folder, and its junk would otherwise sync to the family. Rates and unknown entities stay as they are. A damaged database is not restored into but brought back at the next start: as the newest, its undo backup would be the one offered then, with the damage in it. An undo backup is taken first, and the restore holds the store's one connection from that backup to its commit, so nothing syncs in between.
- **Deleted entries.** A delete blanks the entry's cells, so its content comes from the newest backup on this device that holds it live (`Store.Deleted`). The entries chosen come back under `revived(id)` (`Store.Revive`) with the timestamps they have in the backup, not a fresh one, so newer edits made elsewhere win; one above the newest timestamp here is lowered to that. An entry whose payment a live entry stands for by now is not offered: it would count twice. Limits: an entry added and deleted between two backups is in none and cannot come back; one that comes back lacks edits made after the backup; each device looks only in its own backups. The list does not say who deleted an entry, because cells carry a write session, not a device.
- **Importing again after a restore.** What a restore took away is new to the next import of a statement or CSV file. `place` alone answers under which ID an entry may be added: its own if the ledger never held it, none if it is here or a person deleted it, and if a restore took it away (`undone`), the answer for `revived(id)`. So devices that restore, revive or import apart end up with one entry. One limit: a payment one device loads again while a person deletes it on another, before the two sync, stays, because they deleted the ID it had before.

## Concurrency

```mermaid
flowchart LR
    uiG["UI goroutine<br/>(Fyne)"] --> store["Store<br/>1 SQLite connection"]
    sync["sync goroutines<br/>server, announce, listen, peers"] --> store
    rates["rate fetcher"] --> store
    bak["daily backup"] --> store
    parse["reading goroutines<br/>statements, backups"] -->|"fyne.Do"| uiG
    sync -->|"OnChange, OnMerge, OnSync<br/>through fyne.Do"| uiG
    rates -->|"OnChange<br/>through fyne.Do"| uiG
```

- `Store` keeps exactly one SQLite connection. UI and sync queue on it instead of failing with "database is locked".
- Background goroutines reach widgets only through `fyne.Do`. They start only once Fyne's event loop runs (`ui.Show`), because until then `fyne.Do` on Android calls its function at once, on the goroutine that asked. Packaged apps are built with Fyne's `migrated_fynedo` tag, which drops its check of that rule: the check takes a stack trace at every change of a widget, about half of a phone's work when the month on screen changes. So in them a widget touched from another goroutine may crash the app: under the tag Fyne's caches are plain maps. `task e2e-live` keeps the check and fails on what it logs. The tests in `internal/ui` never had it, as Fyne's test driver does not check, and nothing tests the callbacks of Android's file picker and camera, which come on its own threads: `task package:android CHECK=1` builds an APK that logs a miss there. Android starts a running app again each time it re-creates the screen, as after Back; the background work goes on as it was.
- A phone freezes the app in the background, timers included, and the monotonic clock stands still while the phone sleeps. So on each return to the screen (`ui.wake`) the app syncs at once and, after 10 minutes or more by the wall clock or on another day, starts the hourly work and the rate fetch without waiting for their turn. On Android it also asks for the time zone again (`cmd/greedster/zone_android.go`). On another day the month on screen becomes the current one, unless the user was looking at another month (`newDay`). A window may stay in focus over midnight, so a redraw after a sync and a new entry look at the day too. Going to the background stops nothing: the seconds before the freeze carry the entry just saved to the family, and a file being read or written is finished.
- On a computer the window used to show nothing more after a pause of over a minute between two frames, as in a sleep. Fyne forgets widgets not drawn for a minute, and the first frame after the pause still goes by the clock from before it, so those on screen are forgotten too, along with the window they are in. `ui.afterSleep` compares the wall clock before every frame and, after a jump of over 5 seconds, repaints the window in the next one, which makes them known again. On a phone Fyne finds the window without that link.
- A bank statement is parsed, a family file is built or merged, a family left is taken into another ledger and a picked file is written on a goroutine of its own behind a progress dialog (`behindProgress`), so a 500-page statement or a large ledger leaves the window responsive. The result reaches widgets only through `fyne.Do`, and so do a statement's entries on their way to the store. Closing the window waits for that work to end. Android's file picker answers on a thread of its own, so the picker's callbacks go through `fyne.Do` too. That thread is the one Android draws the app on, and a cloud folder may take seconds to open a file, so there the file opens only at the first read or write (`fyne.patch`), behind the same dialog. A picked file is read the same way, with a "Cancel" button, before the app decides what it is (`importPicked`). Neither "Cancel" nor closing the window waits for a source that does not answer: the read under way is left to a goroutine that touches nothing of the app and closes the file after it (`readPicked`). CSV parsing stays on the UI goroutine, as it is fast.
- Background work has one lifetime: a context per device, a child of it per family. Closing the window cancels it and waits for every goroutine (upkeep, rate fetches, syncs out and in; the server's `Shutdown` waits for the syncs it is answering, and after `exitGrace` their connections are closed, so only a merge under way is waited for) before the ledgers close, so no merge or backup runs on a closed database. Leaving a family cancels its upkeep. A request to a peer, the rate source or GitHub carries the context, so a device that never answers does not hold up the exit. Ctrl+C, `kill` and the end of a session in Linux end it the same way (`quitOnSignal`): Fyne's own signal handler, which it replaces, ends the event loop first, and `fyne.Do` would then run its functions on background goroutines.
- The restore list, which opens, checks and counts every backup, and the list of deleted entries are read on a goroutine of their own behind a progress dialog with a "Cancel" button. Cancelling it or closing the window ends the read after the backup at hand. The restore itself runs the same way without "Cancel", as its undo backup takes it back, and closing the window waits for its end.
- `Home.Ledgers` changes on the UI goroutine only; `LAN` swaps its node list whole (`Add`, `Remove`), so a sync in flight keeps the list it started with. A node without a code yet is skipped by sync and the rate fetcher, so a blank ledger stays blank.

## User interface

What each screen shows is in the code. Here is what a change to them must not break.

- One window with three pages, "Entries", "Totals" and "Settings", under a dock that floats over them (`newDock`). Every screen fits a phone's width, and `TestScreens` draws them all.
- First run, and "Add a family" later, ask whether the family is new or already on another device (`familyWay`). Neither answer is chosen beforehand, and with the second an empty code is refused: a new family made instead would never sync with the one meant. A ledger with entries but no code, such as one brought back from a backup without its code, opens on the second answer.
- Tips (`tips.go`) are one list in the code, shown whole on the "How to use Greedster" page. Those with a key also stand on the page they are about until closed; on "Entries" they come one at a time, the next on another day or start. A released key stays with its tip: under a new key the tip comes back to everyone who closed it.
- The balance and charts take no rate but the entry's own; a missing one is named with how many entries the sums leave out and whether it is still to come. Only the hamster's verdict (`Totals.Guess`) and the search by amount (`Worth.Guess`) guess, at the last rate out before the day.
- The list of entries is the app's own (`entryList`): Fyne's redraws all rows it shows for every row whose height changes. It keeps the room of all its rows and draws only those on screen.
- The search (`internal/ui/search.go`, `topics.go`) stores nothing: topics, periods and what was typed live in the code and in memory. It says how it understood the days and amounts, so a query misunderstood does not pass for "spent nothing".
- The date field is a calendar of the app's own, not Fyne's `DateEntry`, which takes the week's first day from the system locale. A date stays a `"2006-01-02"` string with no time of day to slip into another zone.
- The family code shows as a QR code (`qr.go`), drawn by the app: its 56 letters, so a phone reads the same code a person would type. `ui.Scan`, set by `cmd/greedster/scan_android.go`, opens the scanner; the code lands in the field and the person saves the form.
- The same scanner fills in a new entry from a receipt, and never saves it: only the QR code is exact. Without a code the print is read (`receipt.Scan`), and a total counts once two pictures agree on it, as one caught in motion loses digits. The form then asks to check it. A phone reads a long receipt whole in over 2 s, so only what may tell the total, the date and the currency is read, and the second picture only around the total.
- A locked window (`lockWindow`) holds nothing but the lock: the pages and dialogs wait outside it, a form as it was filled, and what background work opens meanwhile joins them. A lock drawn over them would let such a dialog out on top, and would go with one that closes under it. So every window and canvas of the app is reached through `lockWindow`, never the one Fyne made.
- A form that cannot save, as on a full disk, stays open as filled under the error, and the next Save finishes what the first began: an entry saved without its monthly rule is then edited, not added again.
- Escape, and Back on a phone, closes what is on top as its own Cancel does. Fyne gives a key only to the widget in focus, so the search and the fields of dialogs are types of our own that pass these keys on (`internal/ui/keys.go`), and every dialog opens through `openDialog`. What Fyne opens over its file dialogs by itself, `fileWindow` makes close the same way. With nothing to close, Back goes through the pages seen, then leaves the app (`goBack`).
- The status in the dock shows only when there is something to say (`status.go`). A success with one device never hides a problem with another.
- Swiping, across the header to another month and under it to another page, exists only in a phone's build: Fyne drops a click whose mouse moves over anything that takes drags.
- The theme (`theme.go`) takes the icon's blue for accents, gold for income and pink for spending: colour-blind readers tell those apart, unlike green and red. The hamster (`hamster.go`) is SVG of filled shapes only: Fyne keeps stroke widths unscaled and drops `<text>`, `scale()` and `fill-rule`.
- UI strings are written in Russian and translated through one English table in `internal/ui/i18n.go`. Fyne's own words come from `fyne.ru.json` and `fyne.en.json` beside it (`translateFyne`), and those of its file dialogs that no translation reaches from `fileWindow`.

## Testing

| Level | Where | What it proves |
|---|---|---|
| Unit | `internal/ledger/*_test.go`, `internal/importer/*_test.go`, `internal/receipt/*_test.go`, `internal/ui/*_test.go` | Merge rules, amounts, crypto, backups; CSV and PDF parsing; codes and print of receipts; translations, categories and UI logic |
| Protocol | `internal/ledger/protocol_test.go`, `testdata/` | Constants, `Cell` JSON, key derivation, import IDs and real sync bodies and family files of earlier versions still read |
| Convergence | `internal/ledger/converge_test.go` | Random edits, deletes, category renames, imports, restores, deleted entries brought back, monthly entries, CSV files saved and loaded back, syncs, family files, restarts and copied databases end in the same cells on every device, with no amount in a currency or category of a kind it was not written with. A statement loaded, also again after restores, has each payment in once unless a person deleted it, and neither that nor bringing entries back counts a payment once more |
| Windows | `task package:windows:test`: the `internal/ledger` tests on the Windows that WSL runs in | Backups, restore and the rest of the storage on Windows files; the tests that listen on the network are skipped, since Windows Firewall would ask about them |
| Hostile input | `internal/ledger/hostile_test.go` | Strangers, poisoned timestamps and amounts, absurd rates, planted backup files |
| End to end | `internal/ui/e2e*_test.go` | Whole devices driven through their forms under Fyne's test driver, synced over loopback HTTP, offline |
| Screens | `TestScreens` with `GREEDSTER_SHOTS=<dir>` | Every screen rendered to PNG at desktop and phone width; without the variable, that every screen opens, once per language and theme |
| Real LAN | `task e2e-lan`: `internal/ledger/lan_test.go` in Docker | Real UDP discovery and port 47231, a Windows-style firewall, a neighbouring family, an app of an older protocol |
| Real app | `task e2e-live`: `internal/ledger/live_test.go` in Docker | The built app under X11 syncs with another container: entries of the family arrive, a neighbouring family's do not, SIGTERM during syncs ends the app with code 0, the list still scrolls after the process stood still for 75 s, no widget is touched off the Fyne thread |

`task check` (lint, arch, tests, and in WSL the Windows ones) is the gate for every change. GitHub Actions runs `task ci` on every push to `main` and pull request: the same without Windows, under the race detector. In `internal/ui` only the end-to-end tests with background work run under it.

## Build and delivery

- `task build` builds for the current machine; it needs CGO and OpenGL headers.
- `task package` cross-builds Windows and Linux in Docker via fyne-cross, using the Go toolchain from `go.mod`, into `dist/`. All package tasks are in `packaging/Taskfile.yml`, and a platform that needs more than a copy has a folder in `packaging/`. The images are pinned by digest, so a replaced image tag cannot reach a release.
- `task package:windows` wraps the Windows build in an MSI, made by wixl from `packaging/windows/greedster.wxs`. It installs per machine and adds inbound Windows Firewall rules for `Greedster.exe` alone on port 47231, from the local subnet only, in every network profile, because Windows 11 marks a new home Wi-Fi as public. A new MSI replaces the old version under a frozen `UpgradeCode` and never touches the data in `%APPDATA%\fyne\<app ID>`; only a real uninstall asks whether to keep it. The MSI is not signed, so SmartScreen warns before it runs.
- `task package:android` makes an APK for 64-bit ARM phones in two steps, each in its own container of one image. `build.sh` builds the app and never sees the family's signing key. `sign.sh` runs without network, signs the app and checks the result; the APK reaches `dist/` only if all of it holds.
- The app tells of a newer release (`internal/ledger/release.go`) and leaves the download to the browser and the install to the system, which checks the APK's signature. It takes a release's version from its tag, `v<Version>`, and makes the link to the file for its system from it. So a tag or file named otherwise, or a move to an address that GitHub does not redirect, is a dead "Download" button in every installed app, and no later version can mend it there. What is new it reads from `packaging/news.json` at that tag, lists by version and language, just as fixed: one file for all versions, so that who skipped some sees them too. The card does not wait for them: they come from another host, which may be slow or blocked. A binary that was not packaged knows no version and asks nothing.
- The APK is installed from a file, not from a store. It needs Android 10 (`minSdk` 29), because older ones know no `hasFragileUserData` and delete the entries on uninstall without asking.
- Android installs an update only if it is signed with the same key as the installed app; without it the only way is to uninstall, which can delete the entries. So a person makes the key once and keeps it outside the repository, and `packaging/android/key.sha256` pins its fingerprint: a build signed with another key is refused, and so is making a second key. The package name `io.github.romanovna.greedster` is as permanent, because another name is another app with no data. It differs from the app ID `io.greedster.app` in `FyneApp.toml`: Google's free developer account registers only a name no phone has seen, phones had that one up to 0.3.0, and on Windows and Linux the app ID names the folder with the entries.
- `packaging/android/` also corrects Fyne, whose Android side loses what was typed and taps on buttons. The patches explain each change in their own comments, and `task lint` checks that they still fit the Fyne in `go.mod`.
  - `back.patch`: Fyne's Java activity, for the keyboard, Back and the colours of the system's bars. The activity comes compiled inside the `fyne` tool, so the build compiles the patched sources with `d8` and replaces `classes.dex`.
  - `fyne.patch`: how Fyne follows a finger, a window opened anew over itself, and files opened off the thread Android draws on. Only the Android build has it. Its tests are inside it, and `task package:android:test` runs them. The part in `internal/cache`, `widget` and `EnsureMinSize` is Fyne's own and goes with the next Fyne release. The rest may go once a release has the same, but the glide may not: Fyne's develop runs it by a clock of its own, which makes the scroll jerk.
  - `AndroidManifest.xml` turns `enableOnBackInvokedCallback` off, as Fyne does not register for the new callback and would never hear of the press, and keeps the app in one window (`singleTop`).
  - `Owner.java` asks for the phone's owner by Android's own `BiometricPrompt`, on Android 10 by the screen of its lock, as `BiometricPrompt` there refuses a phone without a sensor. It also hides the app in the list of recent apps. On Android 10 to 12 hiding it blocks screenshots too.
  - `ScanActivity.java` is the scanner of QR codes and receipts, since Fyne has no camera. ZXing, a jar pinned by checksum in the `Dockerfile`, reads the frames in memory; none is stored or sent. For a receipt a frame is 3840 by 2160 where the camera can give it, else 1920 by 1080: people hold all of a receipt in view, and 48 letters in half the width of a smaller frame blur. A QR code is sought at half that size and beside the reading of print: it is exact, and waiting for each picture to be read it got one frame in a second.
- The print of a receipt is read on the phone too (`cmd/greedster/reader_android.go`), by ONNX Runtime and three networks of PaddleOCR: one finds the text, one reads Cyrillic and one Thai, both with Latin. On 48 photos of real receipts they saw the right total 45 times, Tesseract 28. The `Dockerfile` pins them by checksum, and `build.sh` puts them into the APK as its assets; git has none of them. They add 23 MB to the APK, and about 200 MB of memory from the first print read until the app closes, 400 more at most while it reads. A phone that cannot run them reads QR codes only.
- ONNX Runtime stays at 1.22.0: 1.32.0 carries Microsoft's telemetry, and `sign.sh` refuses a library with it.
- The licenses of everything in the app are part of its binary (`internal/ui/licenses.txt`), not files beside it: most of them must go with every copy, an APK and an MSI have no common place for files, and a copied binary would lose them. `packaging/licenses.sh` collects them from the modules that the three platforms link, plus `packaging/licenses/` for what the build images add. It takes license files only: a notice that is only in a comment of someone's source is not found, except for the Wayland code in GLFW.
- `FyneApp.toml` at the repository root carries the app ID, version, build number and the path of the icon; Android's package name is `ANDROID_ID` in `packaging/Taskfile.yml`. Android installs only a build whose number is not lower than that of the installed app.

## Known limits

Each, except how far and when sync reaches, Google's rule, two deletes at once, what filing by choices misses and how receipts are read, is marked in code with a `shortcut:` comment that says when to upgrade.

| Limit | Upgrade when |
|---|---|
| On Linux the family code, and for a week the LAN key of the one it replaced, sits in `meta` in the clear, like the ledger | Before sync leaves the LAN: seal both with a key from the Secret Service, which needs D-Bus as a direct dependency |
| A phone syncs only while the app is on its screen, right after a save and on each return to it. Android freezes an app in the background, and a service that keeps it awake costs battery. Two phones that are never open at the same time do not meet unless a computer stands between them | Such a family shows up: sync over the internet |
| Google starts to require registered developers worldwide in 2027 ([FAQ](https://developer.android.com/developer-verification/guides/faq)). After that a phone neither installs nor updates an app of an unregistered one, unless its owner goes through a one-time setup with a day's wait. The package name and the key are registered in a free limited distribution account, so the APK goes only onto the phones authorized there, 50 at most | People outside that list want the APK: a full account, for $25 and an ID |
| Sync reaches only devices on one LAN, or typed addresses; a family file moves entries only by hand | Family devices live on different networks and exchanging files by hand is not enough |
| A purchase that is there twice, typed and from a statement, is gone if two people each delete a different one before a sync | Families lose entries that way: tell of it after the sync |
| A choice is remembered by the bank's note, and a version before the field `bank` lost it when a person wrote over it. Such a payment tells later statements nothing until its own statement is imported again. It may be any shop's (`Entry.NoteAsRead` tells that its note was rewritten), so while one lies in the category corrected, or anywhere if a payment put back in `Прочее` is filed again, the others do not go along: they need 2 choices like them | Every device has the field and the old statements were imported again: drop `reworded` in `saveEdit` |
| A friend who never sends money back, or does so to a bank that names nobody (Sber, Halva, Bangkok Bank), is filed like a mechanic: after two like choices | Families find such transfers in a wrong category |
| A match with a typed entry is a guess. Two wrong ones of like amounts, with payments to one person or to one shop the family never filed, and in one category, file the like payments there | Families find such payments in a wrong category |
| An entry a person filed since the backup goes back to `Прочее` with the restore's timestamp, or their choice would win, so it passes for a person's choice too and follows no other | Families restore to undo filing: stamp the category one above the choice and mark it as the app's |
| The print of a receipt gives its total, date and currency alone, in Russian, English or Thai. Two readings can agree on a wrong total, so a person checks it | Families shop where receipts are in other letters, or save wrong totals |
| Halva statements are read for own money only; one with a purchase on credit fails | Such a statement shows up: read the borrowed column |
| A regular payment that slips over a month's end, two in one month and none in the next, counts as a new one, so its rise may go untold | Families miss rises: count days between payments |
