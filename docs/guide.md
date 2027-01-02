# Greedster guide

English | [Русский](guide.ru.md)

## On a computer

Download the app from the [releases page](https://github.com/romanovna/Greedster/releases/latest).

On Windows, run `Greedster-<version>-windows-amd64.msi`. The installer is not signed, so Windows may say it protected your PC: click "More info" → "Run anyway".

On Linux, unpack `Greedster-<version>-linux-amd64.tar.xz` into a folder of its own and run `make user-install` there.

To update, close Greedster and install the new version over the old one: your entries stay.

## On an Android phone

### Install

You need Android 10 or later and a 64-bit phone. Download `Greedster-<version>-android-arm64.apk` to the phone from the [releases page](https://github.com/romanovna/Greedster/releases/latest) and tap the file. If Android refuses to install it, tap "Settings" and turn on "Allow from this source". If Android blocks the app because of its developer check, ask the author in [Issues](https://github.com/romanovna/Greedster/issues) to add your phone to the list in Android Developer Console: it holds 50 phones at most. Everyone can read Issues, so never post your family code there.

### Update

When a new version is out, a card above the entries says so and names the main change. "What's new" on it opens the whole list. Tap "Download" on the card and install the file the same way, over the old version. If you closed the card, the new version is still in "Settings" → "About". **Do not uninstall the old version first, or you may lose your entries.** If Android says that the "package conflicts with an existing package", the file was signed by someone else: download it from the releases page. If it calls the package invalid, the file was not downloaded completely or is older than the installed app.

### Versions 0.3.0 and older

Android treats versions 0.3.0 and older as a different app: a newer version installs beside the old one, without the entries. Let the old one sync with a computer, or save a family file in it, and close it. In the new one, join the same family by its code, then wait for the entries or load the file. **Uninstall the old one only after you have checked the entries in the new one.**

### Lock the app

To lock the app, turn on "Settings" → "Unlock with fingerprint or PIN". Greedster then asks for your fingerprint or PIN when it starts and after a minute off the screen, and its contents are hidden in the list of recent apps; on Android 12 and older, screenshots of it are blocked too. The PIN is the phone's own, so whoever knows it can open Greedster too. Without a screen lock on the phone, Greedster opens without asking. Even with this lock off, a phone with a screen lock asks the same way before it shows, shares or replaces the family code, joins a family by a code or brings back one you left. That way, nobody you hand the phone to can connect a device of their own and keep getting your entries.

### Before you uninstall the app or change phones

When you uninstall the app, Android asks whether to keep its data, and the box is unticked by default. Unless you tick it, all entries and backups are deleted from the phone. Before you change phones, check that the entries are on another family device, or move a family file to the new phone. Either way, write down the family code. Google's cloud backup does not hold the entries.

## Connect another device

On a device of the family, open "Settings" → "Family “…”" and find the "Family code" field.

- **A phone.** Tap the QR icon in that field. On the new phone, choose "Join with a code", tap "QR" and point the camera at the first device's screen. Enter your name and tap "Get started".
- **A computer.** Copy the code (if the first device is a phone, tap the share icon) and send it to yourself. On the computer, choose "Join with a code", paste the code, enter your name and click "Get started". Once the computer is in, delete the message: the code opens all your entries.

Then open Greedster on both devices on the same home network, and the entries appear by themselves.

## Everyday use

- **Receipts.** On an Android phone, tap "Scan receipt" in a new entry and point the camera at the receipt. The amount and date fill in from its QR code or printed text. Check them before you save.
- **Another month.** On a phone, swipe left or right across the header with the balance. The arrows beside the month's name do the same, and a tap on the name opens the whole year.
- **Search.** It understands shops, amounts and dates: "fuel", "over 10,000", "October 2025".
- **Monthly entries.** Tick "Repeat monthly on the 16th" in an entry's form, and the app adds the same entry every month. Untick it, and the repeat stops on every device. If you delete one of these entries, only its month is skipped.
- **Currencies.** Totals are in the main currency and in $ at the rate on each entry's date. The main currency is ₽ until you choose another in "Settings" → "Main currency". It is the same for the whole family. A rate comes out a day or two later. Until then the totals that need it leave the entry out, and a line under the header says how many entries are waiting. There are no rates before 6 March 2024: totals leave out older entries in other currencies.
- **Savings goal.** The hamster is happy when you save at least 20% of your income. Choose 10, 30 or 50% instead in "Settings" → "Savings goal". It is the same for the whole family. A new goal starts with the current month, and past months keep theirs.
- **Quarters.** A quarter closes two weeks after its end, so you have time to add the last entries and statements. Then a card on "Entries" says for a month whether it closed in the black or in the red. Tap it for the details. They are also in "Totals" → "Trends" → "Quarters". If you add entries of that quarter later, it is worked out again.
- **Categories.** You can add your own, with an icon the whole family sees.
- **Several families.** Add them in "Settings" → "All families". Each syncs only with its own devices.
- **New versions.** Once a day the app checks GitHub for a new version and offers to download it.
- **Tips.** They show on the app's pages until you close them. The full list is in "Settings" → "How to use Greedster".

## Sync

Devices of a family on the same network find each other and exchange entries while Greedster is open on both. A phone syncs only while Greedster is on its screen. When something needs you, a line above the buttons at the bottom says so.

If devices don't see each other:
- Install the same version of Greedster on all of them. The version is in "Settings" → "About".
- Let port 47231 (TCP and UDP) through the firewall. The Windows installer does it for the local network.
- Add their IP addresses or computer names in "Settings" → "Sync" → "Device addresses".

A device away from home gets the entries by file. Choose "Settings" → "Save a family file", send the file to that device and import it there with "Settings" → "Import from a file". Newer edits win, and deleted entries stay deleted. A file goes one way, so to exchange entries each device sends its own.

## Keeping your entries safe

- **The device is lost.** Its backups are lost with it, so add a second device to the family, or keep a family file somewhere else. Keep the family code too: a file opens only with the code it was saved under. On Windows the code does not move to another computer with the app's folder, nor does it survive a reinstall of the system. After changing the code, save a new file.
- **Something went wrong in the entries.** "Settings" → "Restore from a backup" takes the whole family back to one of the last 7 days or 12 months, and can be undone. Everything entered or imported after that backup is deleted on every device: import the statements again and re-enter the rest. To bring back only some deleted entries, use "Settings" → "Deleted entries". An entry deleted the day it was added is in no backup and cannot be brought back.
- **The database is damaged.** The app offers to bring the family back from its last backup. The rest comes from the other devices. If the app asks for the family code, enter it.
- **You leave a family.** Its entries stay on the other devices and are deleted from this one 30 days later, with the backups. Until then you can bring them back in "Settings" → "All families". If the family has no other device and no family file, after that they are gone for good.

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
- An entry you typed counts as a transaction in the statement if both have the same type and currency, their dates are at most 3 days apart and their amounts differ by at most 10%. Your entry takes the statement's amount, keeps its date, category and note, and gets a ✓. If several fit equally well, the transaction is imported beside them, and you delete the extra one. Before importing, the app says how many match and how many may be there twice.
- Transfers within the family are skipped. The family is everyone whose statements were imported on any of its devices. When a new person's statement arrives, earlier transfers to and from them that came from a statement are deleted after you confirm.
- Payments to well-known chains get their category by themselves, such as Makro in "Groceries". For other shops, change the category of one payment, and the rest go along, in past months and in later statements. A well-known chain or a person needs two such payments of similar amounts. Categories you chose yourself stay. Where the app is not sure, the payment stays in "Other".
