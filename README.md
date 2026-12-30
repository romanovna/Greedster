# Greedster

English | [Русский](README.ru.md)

A family income and expense tracker. Every device keeps its own copy of the entries and syncs over the home network. No server, no cloud.

## Features

- Income and expenses in RUB, USD, EUR, CZK, THB and PHP, with totals in ₽ and $ at the rate of each entry's date. A rate comes out a day or two later; until then a line under the header says how many entries wait for one.
- "Entries": the entries day by day, with the month's categories to filter by and a search that understands shops, amounts and dates: "fuel", "over 10,000", "October 2025".
- "Totals": the month against last month and last year, a forecast for its end, categories, a calendar of spending, and trends over years.
- A hamster that shows how the month goes: sad when spending outruns income, happy when at least a fifth of the income is saved.
- Monthly entries: tick "Repeat monthly on the 16th" in an entry's form, and the app adds the same entry every month. Unticking it stops the repeat on every device; deleting one entry skips only that month.
- On an Android phone, a new entry from a receipt: point the camera at it, and the sum and date fill in from its QR code or its print.
- Categories of your own, with an icon the whole family sees.
- Import of bank statements in PDF. Export to CSV for Excel, and import back.
- Several families on one device, each synced only with its own devices: "Settings" → "All families".
- Everything sent over the network, and every family file, is encrypted with the family code.
- On an Android phone, an optional lock: Greedster opens only by your fingerprint or the phone's PIN.
- Daily backups on the device.
- Once a day it asks GitHub whether a new version is out, and offers to download it.
- Tips on the pages they are about, until you close them, and the full list in "Settings" → "How to use Greedster".
- Russian and English interface, light and dark theme.

## Getting started

1. Download the app from the [releases page](https://github.com/romanovna/Greedster/releases/latest) and install it on every device. For a phone, see [On an Android phone](#on-an-android-phone). On Windows, run `Greedster-<version>-windows-amd64.msi`. The installer is not signed, so Windows may say it protected your PC: click "More info" → "Run anyway". On Linux, unpack `Greedster-<version>-linux-amd64.tar.xz` into a folder of its own and run `make user-install` there. A new version installs over the old one and keeps the entries.
2. On the first device, choose "New family": the app makes a new code.
3. Open "Settings" → "Family “…”" there. To add a phone, tap the QR icon in the "Family code" field, then on the phone choose "Join with a code", tap "QR" and point the camera at the first device's screen. To add a computer, copy the code, then on the computer choose "Join with a code" and paste it. If the first device is a phone, tap the share icon and send the code to yourself; once the computer is in, delete that message: the code opens all your entries.

## Sync

Devices of a family on the same network find each other and exchange entries while Greedster is open on both. When something needs you, a line above the buttons at the bottom says so.

If devices don't see each other:
- Install the same version of Greedster on all of them. The version is in "Settings" → "About".
- Let port 47231 (TCP and UDP) through the firewall. The Windows installer does it for the local network.
- Add their IP addresses or computer names in "Settings" → "Sync" → "Device addresses".

A device away from home gets the entries by file. "Settings" → "Save a family file", send it, and load it there with "Settings" → "Import from a file". Newer edits win, and deleted entries stay deleted. A file goes one way, so to exchange entries each device sends its own.

## Keeping your entries safe

- **The device is lost.** Its backups are lost with it, so have the family on a second device, or keep a family file elsewhere. Keep the family code too: a file opens only with the code it was saved under. On Windows the code does not move to another computer with the app's folder, nor does it outlive a reinstall of the system. After changing the code, save a new file.
- **Something went wrong in the entries.** "Settings" → "Restore from a backup" takes the whole family back to one of the last 7 days or 12 months, and can be undone. Import the statements loaded since that backup again. To bring back only some deleted entries, use "Settings" → "Deleted entries".
- **The database is damaged.** The app offers to bring the family back from its last backup. Then enter the family code, and the rest comes from the other devices.
- **You leave a family.** Its entries stay on the other devices and leave this one 30 days later. Until then "Settings" → "All families" can bring them back.

## On an Android phone

You need Android 10 or later and a 64-bit phone. Download `Greedster-<version>-android-arm64.apk` to the phone from the [releases page](https://github.com/romanovna/Greedster/releases/latest) and tap the file. When Android refuses, tap "Settings" and turn on "Allow from this source". If Android blocks the app because of its developer check, ask the author to add your phone to the list in Android Developer Console: it holds 50 phones at most.

When a new version is out, a card above the entries says so. Tap "Download" in it and install the file the same way, over the old version. If you closed the card, the new version is still in "Settings" → "About". **Do not uninstall the old version first: the entries are in it.** If Android says that the "package conflicts with an existing package", the file was signed by someone else: download it from the releases page. If it calls the package invalid, the file did not arrive whole or is older than the installed app.

To Android, version 0.3.0 and older are another app: a newer one installs beside them, without the entries. Let the old one sync with a computer, or save a family file in it, and close it. In the new one join the same family by its code, then wait for the entries or load the file. **Uninstall the old one only after you have checked the entries in the new one.**

The phone syncs only while Greedster is on its screen.

To lock the app, turn on "Settings" → "Unlock with fingerprint or PIN". Greedster then asks when it starts and after a minute off the screen, and its picture is hidden in the list of recent apps; on Android 12 and older, screenshots of it are blocked too. The PIN is the phone's own, so whoever knows it can open Greedster too. Without a screen lock on the phone, Greedster opens without asking. Even with the app not locked, a phone with a screen lock asks the same way before it shows, shares or replaces the family code, joins a family by a code or brings back one you left. So nobody you hand it to can go on getting your entries.

Uninstalling the app asks whether to keep its data, and the box is unticked. Without the tick, all entries and backups are gone from the phone. Before you change phones, check that the entries are on another family device, or move a family file, and write down the family code. Google's cloud backup does not hold the entries.

## What you can import

"Settings" → "Import from a file", or a long press on + at the bottom (a right click on a computer).

| File | What works |
|------|------------|
| Family file | A file saved with "Save a family file" in a family with the same code. |
| CSV | A file exported from Greedster, or a table with the columns Date, Type, Category, Amount, Currency. Note, Author and ID are optional. Column names can be in English or Russian. |
| PDF | An account statement from KBank, Bangkok Bank, Bank Saint Petersburg (Банк «Санкт-Петербург»), Sber (Сбербанк) or VTB (ВТБ), or a Sovcombank Halva card statement (Совкомбанк «Халва»). |

About statements:
- Only PDFs issued by the bank work, not scans or photos. The app asks for a statement's password and never stores it.
- If the transactions don't add up to the statement's own figures, nothing is imported. A Halva statement with a purchase on credit is not read yet. Other card statements are not tested.
- Importing the same file again adds no duplicates and does not undo your edits.
- An entry you typed, of the same type and currency and within 3 days and 10% of a transaction's amount, counts as that transaction. It takes the statement's amount, keeps its date, category and note, and gets a ✓. If several fit equally well, the transaction is imported beside them, and you delete the extra one. Before importing, the app says how many match and how many may be there twice.
- Transfers within the family are skipped. The family is everyone whose statements were imported on any of its devices. When a new person's statement arrives, earlier transfers to and from them that came from a statement are deleted after you confirm.
- Payments to well-known chains get their category by themselves, such as Makro in "Groceries". For other shops, change the category of one payment, and the rest go along, in past months and in later statements. A well-known chain or a person needs two such payments of like amounts. What you filed yourself stays. Where the app is not sure, the payment stays in "Other".

## Building

You need Go (version in `go.mod`) and [go-task](https://taskfile.dev).

```sh
task build    # for this machine: needs CGO and OpenGL/X11 headers
task package  # Windows installer and Linux bundle in Docker, output in dist/ (one platform: task package:windows)
task package:android  # Android APK in Docker, signed with the key of this repository's family; to use your own, make it
                      # with task package:android:key OWN=<folder> and add OWN=<folder> here too
task check    # linters, layer check and tests
```

Development rules and the data format are in [AGENTS.md](AGENTS.md). How the app is built: [docs/architecture.md](docs/architecture.md).

## License

© 2026 romanovna. [GNU GPL v3.0 or later](LICENSE). The app also contains the work of others: Go modules, the Nunito font, the [Phosphor](https://phosphoricons.com) category icons and, on Android, the QR code reader [ZXing](https://github.com/zxing/zxing), and [ONNX Runtime](https://github.com/microsoft/onnxruntime) with the networks of [PaddleOCR](https://github.com/PaddlePaddle/PaddleOCR), which read the print of receipts. All their licenses are in [internal/ui/licenses.txt](internal/ui/licenses.txt) and in the app, in "Settings" → "About" → "Licenses".
