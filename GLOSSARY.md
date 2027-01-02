# Greedster

Greedster keeps a family's income and expenses on each of its devices, and the devices sync with each other without a server.

## Language

### Families and money

**Family**:
One or more people whose money is one financial history. Grandma, whose books Mama keeps, is a family of her own. A family is in Greedster when some device keeps its entries, whether or not its members have one.
_Avoid_: household, group

**Ledger**:
A family's entries and all that is kept with them. Every device of the family holds it whole, and sync makes them alike. The app's own texts only say family.
_Avoid_: journal

**Family account**:
A bank account of a family member, learned from the statements imported into the family.
_Avoid_: kin, own account

**Transfer within the family**:
Money moving between two family accounts: neither income nor expense. Money sent to anyone outside the family, relatives in another family included, is an expense, unless it is a debt they owe back.
_Avoid_: internal transfer, kin transfer

**Entry**:
One income or expense of a family: a date, an amount in one currency, a category, a note and an author.
_Avoid_: record, transaction, operation, row

**Kind**:
Whether an entry is an expense or an income. In Russian they are «расход» and «доход», never «трата». Forms and CSV files label it «Тип», "Type".
_Avoid_: type, sign

**Category**:
What an entry was for, such as Food or Rent, under one name on every device of the family whatever its language.
_Avoid_: tag, group

**Preset category**:
A category that comes with the app; any other is the family's own.
_Avoid_: default category, system category

**Note**:
Free text on an entry, usually the shop or the payee.
_Avoid_: comment, description, memo

**Shop**:
The shop or company that a note names. A bank puts words and codes of its own around it, so entries with different notes can have the same shop.
_Avoid_: merchant, vendor

**Bank's note**:
The text a statement gives an entry. A family member may write their own note over it; the app keeps the bank's beside it, unseen, and knows the other side by it. An entry typed by hand has the one of the payment it was matched with.
_Avoid_: description, original note

**Other side**:
Whom the bank's note of a statement's entry names: a shop or, in a transfer, a person with the last digits of their account if the bank prints them. Cash and some banks' transfers name nobody.
_Avoid_: counterparty, recipient, contact

**Topic**:
Something a family looks for in words its entries need not hold, such as fuel or taxi: the words for it and the shops that sell just that. Each belongs to a preset category, and may be all of it or a part. A statement's payment to one of these shops goes to that category unless the family chose another or the name may mean something else.
_Avoid_: synonym group, tag, subcategory

**Regular payment**:
An expense that comes once a month under one category and shop, whoever types or imports it. The app tells of one whose price went up. Unlike a series, nobody has to set it up.
_Avoid_: subscription, recurring payment

**Author**:
The person who signs an entry: the user of the device it was made on.
_Avoid_: owner, creator

**Duplicate**:
A new entry prefilled from an existing one.
_Avoid_: copy

**Series**:
The entries that repeat monthly on one day of the month, from the one where repeating was ticked until it is unticked. Ticking it again goes on with the same series.
_Avoid_: recurring payment, template, subscription, repeat rule

**Monthly entry**:
An entry the app adds on its own for one month of a series.
_Avoid_: copy, recurring entry

**Receipt**:
What a shop prints or shows for a purchase. The phone's camera reads its sum and date into a new entry, exactly from its QR code or, without one, from its print; a person checks and saves it.
_Avoid_: check, slip

**Statement**:
An account statement in PDF issued by a bank, imported as entries.
_Avoid_: extract, bank PDF

**Payment**:
One line of a statement: money that came into the account or left it. An import makes an entry of each one the family has not imported yet, unless it is a transfer within the family or matches an entry typed by hand. The app's own texts call it «операция», "transaction".

**Filing**:
Giving an entry its category. A person does it by hand; a payment's entry the app files on its own, under the category the family chose for that shop or person, else the one the shop is known for, else Other. The app never changes a category a person chose.
_Avoid_: auto-categorization

**Match**:
A payment in a statement and the entry typed by hand that stands for it: the payment is not imported on its own. If the entry is gone and nobody left the payment out knowingly, the payment comes in as if imported.
_Avoid_: reconciliation, link

**Confirmed entry**:
An entry that a statement shows with its sum, and whose sum, kind and date nobody has changed since: imported from it, or typed by hand and matched with a payment in it. In Russian it is «сверено».
_Avoid_: verified, reconciled, checked

**Family code**:
The random secret that lets a device into a family; devices with the same code sync. A device shows it as letters or as a QR code for a phone to read.
_Avoid_: password, PIN

**Family file**:
A file with everything a family keeps, sealed with its family code. It carries entries to a device the home network does not reach, and is a copy off the device.
_Avoid_: sync file, export, backup

**Leave**:
To stop keeping a family on one device. Its entries stay on the family's other devices; on this one they can be brought back without the code for at least 30 days, and then they are deleted, or sooner if someone asks or another ledger of the same family here has taken them in.
_Avoid_: log out, delete

### Tabs

Planned: the app has no tabs yet. How they are to be stored is in [ADR 0001](docs/adr/0001-tabs-are-a-signed-log.md).

**Tab**:
The bills of one evening or one trip, shared by several people who each keep their own money, in one currency. It lives days or weeks, until everyone has settled; costs shared for months, as roommates share them, are not a tab.
_Avoid_: quick wallet, wallet, split, group, outing

**Participant**:
A person in a tab, whether or not they have Greedster. In a tab they stand for the family whose money they spend there; with no family named, they are a family of their own. One with Greedster is added by their own family, by themselves or a family member, and stays with it for the whole tab; one without Greedster can be added by anyone.
_Avoid_: member, user, friend

**Mediator**:
Any participant with Greedster, acting on the word of a family that no device in the tab keeps: changing the bills its participants paid, recording what it paid, received or forgave, and taking its forgiveness back. Once a device that keeps the family joins the tab, what mediators recorded for it waits for the family to confirm it.
_Avoid_: proxy, organizer, admin

**Claim**:
A family taking as its own a participant someone else added, once that person has Greedster. A participant claimed by two families belongs to neither until one takes its claim back, and meanwhile their shares reach no family's entries.
_Avoid_: bind, link, take over

**Bill**:
What one participant paid for several at once, such as the pub's check, made of items. Only the family of the participant who paid it changes or removes it, through a mediator when no device in the tab keeps that family. A bill entered by mistake is removed: its shares leave the families' entries, and what was already paid on it becomes an overpayment.
_Avoid_: expense, cost, receipt, check

**Item**:
One line of a bill, such as a drink or a dish, shared equally among the participants who had it.
_Avoid_: position, product

**Share**:
The part of a bill that falls on one participant. For the participant's family it is an expense on the bill's date, whether or not anyone has settled yet, under Eating out with the tab and bill in its note. The family may change that entry's category and note; its amount and date follow the bill, and it cannot be deleted there, only by removing the bill. Forgiving reaches the families' entries the same way.
_Avoid_: portion, part

**Debt**:
What one family owes another on one bill: its participants' shares of a bill that a participant of the other family paid, less what it has settled. Debts are never netted across bills or families. What a family member paid for people outside the family is a debt owed to the family, not an expense: only the family's own shares are expenses. A debt under one unit of the tab's currency is forgiven by itself.
_Avoid_: loan, IOU

**Overpayment**:
What a family paid on a bill beyond its shares, after the bill shrank or was removed: a debt the other way, owed back by the family of the participant who paid the bill.
_Avoid_: refund, change

**Settlement**:
A payment against a debt or an overpayment: neither income nor expense. A new one is never more than is left; one marked before the bill shrank is confirmed in full, and the excess is an overpayment. It counts once someone whose device keeps the receiving family confirms it, or when a mediator records it for that family.
_Avoid_: repayment, refund, transfer

**Forgive**:
To give up a debt or an overpayment that will not be paid. The family owed does it, through a mediator when no device in the tab keeps it. On the day it is forgiven, or on the bill's date if that is later, it becomes an expense of the family that gave the money up and an income of the family that kept it. It shrinks with the debt when the bill changes, and taking it back opens the debt again.
_Avoid_: write off, cancel

**Tab code**:
The random secret that lets a device into a tab, as a family code lets it into a family. The tab's bills and settlements sync between the devices of every participant who has Greedster; no family's own entries go there. Each change in a tab is signed by the family that made it and is never rewritten: only a newer change undoes it.
_Avoid_: tab password, invite

**Settled tab**:
A tab with bills and no open debts: every one paid or forgiven, and no settlement waiting to be confirmed. Only a settled tab can be archived; a change that leaves someone owing again reopens it, archived or not. Each device deletes an archived tab 90 days after it saw the tab archived, and from then on the tab can no longer change; the shares stay in the families' entries.
_Avoid_: closed tab, finished tab

### Rates

**Rate**:
How many units of a currency one US dollar bought on a date: the rate source's figure for that day, or for its last day before it.
_Avoid_: course

**Main currency**:
The currency a family counts its sums in: totals, charts and a search by amount. All its devices share one, RUB until someone picks another. Unless it is USD, the same sums in US dollars stand beside them.
_Avoid_: base currency, default currency, home currency

**Missing rate**:
No rate for the date of an entry, as a rule because it is not out or not loaded yet; before 6 March 2024 there is none and never will be. Sums leave the entry out while it is missing, except that one in the main currency counts in it at once and only the sums in $ wait. Meanwhile only the hamster's mood and a search by amount go by the last rate before that date.
_Avoid_: provisional rate, estimated rate

### Reports

**Hamster mood**:
How the hamster shows a month: thin and sad by its last coin when spending outran income, calm by one coin when next to nothing was saved, under a twentieth of income, winking over a few coins from there up to the savings goal, fat and laughing over a heap of them once it is reached, asleep without any on an empty month or one it cannot judge for want of a rate. By a quarter it shows its verdict the same way, and does its books in glasses until the quarter closes. In the header a running month goes by its forecast. Beside a problem with a family or its sync the hamster is worried.

**Savings goal**:
The share of its income a family means to save, by which the hamster judges a month. All its devices share one, 20% until someone picks another. It holds from the month it is picked in: earlier months keep theirs.
_Avoid_: target, budget, limit

**Balance**:
What a month, a quarter or a year kept back: its income minus its expense.
_Avoid_: stash, savings

**Verdict**:
How a quarter stands, as a company closes its own: in plus or in minus once it is closed, still open until then. It closes two weeks after its end, as statements come late. It is never locked: its verdict follows the entries, later ones too. It goes by the savings goal of its last month.
_Avoid_: result

**Usual month**:
The median spending of the three months before that spent anything.

**Pace**:
A month's spending added up day by day.

**Corridor**:
The least to the most that the three months before a month had spent by each day.

**Trends**:
How the family's money goes from month to month, quarter to quarter or year to year. A span still running is set against as many days of the one before.
_Avoid_: dynamics, analytics, statistics

**Forecast**:
What a running month will come to at its end: what is in so far plus what the month before added after the same day.
_Avoid_: projection, estimate

### Devices

**Device**:
One installation of Greedster on a computer or phone, holding every entry of each family it is in, and every tab once the app has them.
_Avoid_: client, node, peer

**Device address**:
An IP address or computer name typed in by hand for a family device whose announcements do not arrive.
_Avoid_: peer, host

**Neighbour**:
A Greedster device on the same network that is in none of this device's families.
_Avoid_: stranger, another family

**Quiet device**:
A family device that has not synced for 7 to 90 days. After that it counts as gone.
_Avoid_: offline device, lost device

**Farewell**:
A device's answer to devices of a family it left, or took a new code for, within the last 7 days: it says why they no longer sync.

**Phone's owner**:
Whoever opens the phone's own screen lock, by the finger, a face the phone trusts or its PIN. Not the author of the entries.
_Avoid_: user

**App lock**:
A setting of one phone: Greedster opens only for the phone's owner. In Russian it is «вход по отпечатку или PIN».
_Avoid_: password, passcode, login

**Tip**:
A few words on what one part of the app does. All of them are in the list "How to use Greedster"; some also stand on the page they are about until someone closes them on that device. A new version of the app is told by the same kind of card, and in "About" instead of that list. In Russian it is «подсказка».
_Avoid_: hint, tour, onboarding card

### Backups

**Backup**:
A family's entries as they were at one moment, saved by a device once a day and before each restore. In Russian it is «копия».
_Avoid_: copy, snapshot, dump

**Undo backup**:
The backup taken right before a restore, so the restore can be undone.

**Restore**:
Bringing the entries on every device of the family back to a backup.
_Avoid_: rollback, revert

**Damaged family**:
A family whose database on one device is damaged. The device can bring it back from its newest whole backup and what can still be read of the database; unlike a restore, that undoes nobody's edits.

**Deleted entry**:
An entry someone in the family deleted. While a backup still holds it, it can be brought back on every device, and unlike a restore that leaves all other entries as they are.
_Avoid_: trash, recycle bin
