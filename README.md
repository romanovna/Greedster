# Greedster

English | [Русский](README.ru.md)

A family income and expense tracker. Every device keeps its own copy of the entries and syncs over the home network. No server, no cloud.

Runs on Windows, Linux and phones with Android 10 or later. There is no version for iPhone or Mac.

## Features

- Income and expenses in RUB, USD, EUR, CZK, THB and PHP, with totals in ₽ and $ at the rate on each entry's date. A rate comes out a day or two later; until then a line under the header says how many entries wait for one.
- "Entries": the entries day by day, with the month's categories to filter by and a search that understands shops, amounts and dates: "fuel", "over 10,000", "October 2025".
- "Totals": the month against last month and the same month last year, a forecast for the month's end, categories, a calendar of spending, and trends over years.
- A hamster that shows how the month goes: sad when spending outruns income, happy when at least a fifth of the income is saved.
- Monthly entries: tick "Repeat monthly on the 16th" in an entry's form, and the app adds the same entry every month. Untick it, and the repeat stops on every device. If you delete one of these entries, only its month is skipped.
- On an Android phone, a new entry from a receipt: point the camera at it, and the amount and date fill in from its QR code or printed text.
- Categories of your own, with an icon the whole family sees.
- Import of PDF statements from KBank, Bangkok Bank, Bank Saint Petersburg, Sber, VTB and Sovcombank's Halva card. Export to CSV for Excel, and import back.
- Several families on one device, each synced only with its own devices: "Settings" → "All families".
- The entries your devices send each other, and every family file, are encrypted with the family code.
- On an Android phone, an optional lock: Greedster opens only with your fingerprint or the phone's PIN.
- Daily backups on the device.
- Once a day the app checks GitHub for a new version and offers to download it.
- Tips on the app's pages, until you close them. The full list is in "Settings" → "How to use Greedster".
- Russian and English interface, light and dark theme.

## Getting started

1. Download the app from the [releases page](https://github.com/romanovna/Greedster/releases/latest) and install it on every device: [on a computer](docs/guide.md#on-a-computer) or [on an Android phone](docs/guide.md#on-an-android-phone).
2. On the first device, choose "New family": the app makes a new code.
3. Connect the other devices. On the first one, open "Settings" → "Family “…”" and find the "Family code" field.
   - **A phone.** Tap the QR icon in that field. On the new phone, choose "Join with a code", tap "QR" and point the camera at the first device's screen.
   - **A computer.** Copy the code (if the first device is a phone, tap the share icon) and send it to yourself. On the computer, choose "Join with a code" and paste it. Once the computer is in, delete the message: the code opens all your entries.
4. Open Greedster on both devices on the same home network, and the entries appear by themselves.

> [!WARNING]
> Install a new version over the old one. Do not uninstall the old one first: the entries are in it.
>
> There is no cloud backup. Add a second device to the family, or [keep a family file somewhere else](docs/guide.md#keeping-your-entries-safe). Write down the family code too: the file does not open without it.

## Guide

- [On a computer](docs/guide.md#on-a-computer): install on Windows and Linux.
- [On an Android phone](docs/guide.md#on-an-android-phone): install, update, lock the app, change phones.
- [Sync](docs/guide.md#sync): what to do when devices don't see each other, and how to send entries by file.
- [Keeping your entries safe](docs/guide.md#keeping-your-entries-safe): a lost device, mistakes in the entries, a damaged database, leaving a family.
- [What you can import](docs/guide.md#what-you-can-import): bank statements, CSV and family files.

To build Greedster or change it, see [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md).

## License

© 2026 romanovna. [GNU GPL v3.0 or later](LICENSE). The app also contains the work of others: Go modules, the Nunito font, the [Phosphor](https://phosphoricons.com) category icons and, on Android, the QR code reader [ZXing](https://github.com/zxing/zxing), and [ONNX Runtime](https://github.com/microsoft/onnxruntime) with the models of [PaddleOCR](https://github.com/PaddlePaddle/PaddleOCR), which read the text of receipts. All their licenses are in [internal/ui/licenses.txt](internal/ui/licenses.txt) and in the app, in "Settings" → "About" → "Licenses".
