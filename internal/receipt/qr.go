// Package receipt reads a receipt the phone's camera sees: the QR code on it (qr.go) or, without one, its printed text. For
// that boxes.go finds where the text is, letters.go reads it, scan.go says what to read of a picture and when two of them
// agree, and text.go finds the total, the date and the currency in the lines.
package receipt

import (
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"greedster/internal/ledger"
)

// FromQR is the entry a QR code on a Russian receipt or bill tells of: kind, amount, currency and, on a receipt, the
// date. false for any other code.
func FromQR(code string) (ledger.Entry, bool) {
	code = strings.TrimSpace(code)
	if strings.HasPrefix(code, "ST0001") {
		return fromBill(code)
	}
	q, err := url.ParseQuery(code)
	if err != nil || q.Get("fn") == "" || q.Get("i") == "" || q.Get("fp") == "" {
		return ledger.Entry{}, false
	}
	kind, known := map[string]string{
		"1": ledger.Expense, // the shop sold
		"2": ledger.Income,  // and took it back
		"3": ledger.Income,  // the shop bought from the person
		"4": ledger.Expense, // and gave it back
	}[q.Get("n")]
	at, err := time.Parse("20060102T1504", q.Get("t"))
	if err != nil {
		at, err = time.Parse("20060102T150405", q.Get("t"))
	}
	amount, bad := ledger.EN.Parse(q.Get("s"))
	if !known || err != nil || bad != nil {
		return ledger.Entry{}, false
	}
	return ledger.Entry{Kind: kind, Date: at.Format(time.DateOnly), Amount: amount, Currency: "RUB"}, true
}

// fromBill reads a bill by GOST R 56042-2014: ST00012|Name=…|Sum=148000, with any character between the pairs.
func fromBill(code string) (ledger.Entry, bool) {
	const head = len("ST00012")
	if len(code) <= head || !strings.Contains("123", code[head-1:head]) {
		return ledger.Entry{}, false
	}
	_, n := utf8.DecodeRuneInString(code[head:])
	for _, pair := range strings.Split(code[head+n:], code[head:head+n]) {
		if sum, ok := strings.CutPrefix(pair, "Sum="); ok {
			sum = "00" + sum // in kopecks, maybe less than a rouble of them
			amount, err := ledger.EN.Parse(sum[:len(sum)-2] + "." + sum[len(sum)-2:])
			if err != nil {
				break
			}
			return ledger.Entry{Kind: ledger.Expense, Amount: amount, Currency: "RUB"}, true
		}
	}
	return ledger.Entry{}, false
}
