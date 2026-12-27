---
status: accepted
---

# Tabs are a signed log that cannot be rewritten

A tab is shared by families who do not trust each other as one family's devices do, and anyone with its tab code can write to it. Under the cells' newest-wins rule a modified app could forge another family's confirmation or forgiveness, overwrite its bill, or erase it with a `deleted` cell. So every change to a tab is an event signed with the acting family's ed25519 key, which is derived from the family code under its own HKDF label. The event's entity is the hash of its content, `Merge` drops a tab cell whose hash or signature does not check, and a change is undone only by a newer event. Debts, statuses and the shares written into each family's entries are derived from the events on every device. The cell schema is unchanged: an event is the value of one cell.

## Considered options

- Rules checked only by the app over ordinary newest-wins fields: the least code, but one modified build can rewrite what another family did.
- Signatures over ordinary fields: an overwrite or a tombstone still erases a signed fact without forging anything.

## Consequences

- A family's public key is its identity in a tab; no separate family id is stored.
- No signature can speak for a family that no device in the tab keeps, so a mediator records for it. Once a device that keeps the family joins, what mediators recorded for it waits for the family's confirmation.
- An event's time is set by its signer, so no rule may depend on which event came first: a participant claimed by two families stays with neither until one takes its claim back.
- A payer can still lie in their own bill, and a leaked tab code lets an outsider read the tab and act as a mediator.
- Rotating a family code changes the family's key; how a tab learns that the old and new keys are one family is not designed yet.
