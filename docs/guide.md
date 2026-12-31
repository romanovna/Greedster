# Greedster guide

English | [Русский](guide.ru.md)

## On a computer

Download the app from the [releases page](https://github.com/romanovna/Greedster/releases/latest).

On Windows, run `Greedster-<version>-windows-amd64.msi`. The installer is not signed, so Windows may say it protected your PC: click "More info" → "Run anyway".

On Linux, unpack `Greedster-<version>-linux-amd64.tar.xz` into a folder of its own and run `make user-install` there.

A new version installs over the old one and keeps the entries.

## On an Android phone

### Install

You need Android 10 or later and a 64-bit phone. Download `Greedster-<version>-android-arm64.apk` to the phone from the [releases page](https://github.com/romanovna/Greedster/releases/latest) and tap the file. When Android refuses, tap "Settings" and turn on "Allow from this source". If Android blocks the app because of its developer check, ask the author to add your phone to the list in Android Developer Console: it holds 50 phones at most.

### Update

When a new version is out, a card above the entries says so. Tap "Download" in it and install the file the same way, over the old version. If you closed the card, the new version is still in "Settings" → "About". **Do not uninstall the old version first: the entries are in it.** If Android says that the "package conflicts with an existing package", the file was signed by someone else: download it from the releases page. If it calls the package invalid, the file did not arrive whole or is older than the installed app.

### Versions 0.3.0 and older

To Android, version 0.3.0 and older are another app: a newer one installs beside them, without the entries. Let the old one sync with a computer, or save a family file in it, and close it. In the new one join the same family by its code, then wait for the entries or load the file. **Uninstall the old one only after you have checked the entries in the new one.**

### Lock the app

To lock the app, turn on "Settings" → "Unlock with fingerprint or PIN". Greedster then asks when it starts and after a minute off the screen, and its picture is hidden in the list of recent apps; on Android 12 and older, screenshots of it are blocked too. The PIN is the phone's own, so whoever knows it can open Greedster too. Without a screen lock on the phone, Greedster opens without asking. Even with the app not locked, a phone with a screen lock asks the same way before it shows, shares or replaces the family code, joins a family by a code or brings back one you left. So nobody you hand it to can go on getting your entries.

### Before you uninstall it or change phones

Uninstalling the app asks whether to keep its data, and the box is unticked. Without the tick, all entries and backups are gone from the phone. Before you change phones, check that the entries are on another family device, or move a family file, and write down the family code. Google's cloud backup does not hold the entries.

## Sync

Devices of a family on the same network find each other and exchange entries while Greedster is open on both. A phone syncs only while Greedster is on its screen. When something needs you, a line above the buttons at the bottom says so.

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
