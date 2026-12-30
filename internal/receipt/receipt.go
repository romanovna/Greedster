// Package receipt reads a receipt the phone's camera sees: the QR code on it or, without one, its printed text.
package receipt

import "greedster/internal/ledger"

// FromQR is the entry a QR code on a Russian receipt or bill tells of: kind, amount, currency and, on a receipt, the
// date. false for any other code.
func FromQR(code string) (ledger.Entry, bool) { return ledger.Entry{}, false }

// FromLines is the entry the printed lines of a receipt tell of, top to bottom: the total, the date if it is one a
// receipt taken today may have, and the currency if the words give it away. false without a total.
func FromLines(lines []string, today string) (ledger.Entry, bool) { return ledger.Entry{}, false }
