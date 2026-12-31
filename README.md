<p align="center"><img src="packaging/Icon.png" width="112" alt="Greedster's icon: a hamster"></p>

<h1 align="center">Greedster</h1>

<p align="center">A family income and expense tracker with no server and no cloud.<br>Every device keeps all the entries, and your devices sync over the home network.</p>

<p align="center"><a href="https://github.com/romanovna/Greedster/releases/latest"><b>Download for Android, Windows and Linux</b></a></p>

<p align="center">English | <a href="README.ru.md">Русский</a></p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/screens-en-dark.png">
    <img src="docs/images/screens-en-light.png" alt="Three screens of Greedster: the month's entries, spending by category and a calendar of spending">
  </picture>
</p>

## What it does

<table>
  <tr>
    <td width="33%" align="center"><b>Reads receipts</b></td>
    <td width="33%" align="center"><b>Imports bank statements</b></td>
    <td width="33%" align="center"><b>Finds any purchase</b></td>
  </tr>
  <tr>
    <td width="33%" align="center"><img src="docs/images/receipt-en.png" width="250" alt="A new entry with the amount and date from a receipt"></td>
    <td width="33%" align="center"><img src="docs/images/statement-en.png" width="250" alt="The question before an import: 45 transactions, 38 of them new"></td>
    <td width="33%" align="center"><img src="docs/images/search-en.png" width="250" alt="A search for fuel over 12 months, with a chart"></td>
  </tr>
  <tr>
    <td width="33%" align="center">Point your phone's camera at a receipt, and the amount and date fill in.</td>
    <td width="33%" align="center">PDF from KBank, Bangkok Bank, Bank Saint Petersburg, Sber, VTB and Sovcombank's Halva card. It recognizes payments you have typed already.</td>
    <td width="33%" align="center">Search understands shops, amounts and dates: "fuel", "over 10,000", "October 2025".</td>
  </tr>
</table>

### The hamster knows how the month goes

<table>
  <tr>
    <td width="25%" align="center"><img src="docs/images/hamster-minus.svg" width="150" alt="A thin, sad hamster with one coin"></td>
    <td width="25%" align="center"><img src="docs/images/hamster-calm.svg" width="150" alt="A calm hamster with one coin"></td>
    <td width="25%" align="center"><img src="docs/images/hamster-norm.svg" width="150" alt="A winking hamster with a few coins"></td>
    <td width="25%" align="center"><img src="docs/images/hamster-plus.svg" width="150" alt="A fat, laughing hamster on a heap of coins"></td>
  </tr>
  <tr>
    <td width="25%" align="center">You spend more than you earn</td>
    <td width="25%" align="center">Next to nothing is saved</td>
    <td width="25%" align="center">Something is saved</td>
    <td width="25%" align="center">A fifth of the income or more is saved</td>
  </tr>
</table>

### And also

- Entries in RUB, USD, EUR, CZK, THB and PHP, with totals in ₽ and $.
- The month against last month and last year, a forecast for its end, and trends over years.
- Monthly entries, such as rent, that add themselves.
- Categories of your own, and several families on one device.
- Encryption: only a device with your family code can read what your devices send each other.
- Daily backups, and deleted entries you can bring back.
- An optional lock by fingerprint or PIN on Android.
- CSV for Excel, both ways.
- Russian and English interface, light and dark theme.

## Getting started

Install Greedster on every device: [on an Android phone](docs/guide.md#on-an-android-phone) or [on a computer](docs/guide.md#on-a-computer). There is no version for iPhone or Mac.

<table>
  <tr>
    <td width="33%" align="center"><b>1. Make a family</b></td>
    <td width="33%" align="center"><b>2. Show its code</b></td>
    <td width="33%" align="center"><b>3. Join it</b></td>
  </tr>
  <tr>
    <td width="33%" align="center"><img src="docs/images/start-en.png" width="250" alt="The first start with 'New family' chosen"></td>
    <td width="33%" align="center"><img src="docs/images/code-en.png" width="250" alt="The family's QR code"></td>
    <td width="33%" align="center"><img src="docs/images/join-en.png" width="250" alt="The first start with 'Join with a code' chosen"></td>
  </tr>
  <tr>
    <td width="33%" align="center">On the first device, choose "New family".</td>
    <td width="33%" align="center">There, open "Settings" → "Family “…”" and tap the QR icon.</td>
    <td width="33%" align="center">On the other phone, choose "Join with a code", tap "QR" and point the camera at the code.</td>
  </tr>
</table>

Then open Greedster on both devices on the same home network, and the entries appear by themselves. A computer joins by the same code, without a camera: [how to connect it](docs/guide.md#connect-another-device).

> [!WARNING]
> Install a new version over the old one. Do not uninstall the old one first: the entries are in it.
>
> There is no cloud backup. Add a second device to the family, or [keep a family file somewhere else](docs/guide.md#keeping-your-entries-safe). Write down the family code too: the file does not open without it.

## Guide

- [On a computer](docs/guide.md#on-a-computer): install on Windows and Linux.
- [On an Android phone](docs/guide.md#on-an-android-phone): install, update, lock the app, change phones.
- [Connect another device](docs/guide.md#connect-another-device): a phone or a computer.
- [Everyday use](docs/guide.md#everyday-use): receipts, search, monthly entries, currencies, several families.
- [Sync](docs/guide.md#sync): what to do when devices don't see each other, and how to send entries by file.
- [Keeping your entries safe](docs/guide.md#keeping-your-entries-safe): a lost device, mistakes in the entries, a damaged database, leaving a family.
- [What you can import](docs/guide.md#what-you-can-import): bank statements, CSV and family files.

Questions and bugs go to [Issues](https://github.com/romanovna/Greedster/issues). Everyone can read them, so never post a family code, a statement or your entries there.

To build Greedster or change it, see [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md).

## License

© 2026 romanovna. [GNU GPL v3.0 or later](LICENSE). The app also contains the work of others: Go modules, the Nunito font, the [Phosphor](https://phosphoricons.com) category icons and, on Android, the QR code reader [ZXing](https://github.com/zxing/zxing), and [ONNX Runtime](https://github.com/microsoft/onnxruntime) with the models of [PaddleOCR](https://github.com/PaddlePaddle/PaddleOCR), which read the text of receipts. All their licenses are in [internal/ui/licenses.txt](internal/ui/licenses.txt) and in the app, in "Settings" → "About" → "Licenses".
