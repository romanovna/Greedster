package importer

import (
	"maps"
	"slices"
	"testing"

	"greedster/internal/ledger"
)

func TestKinWithin(t *testing.T) {
	k := Kin{
		Accounts:  map[string]string{"7770001234": "MISS JANE DOE", "40817810000000000002": "Иванов Иван Иванович"},
		Transfers: map[string]string{"OLD": "2026-07-03 income 500000 THB"}, // a KBank side seen before
	}
	entry := func(id, date, kind string, amount int64, note string) ledger.Entry {
		return ledger.Entry{ID: id, Date: date, Kind: kind, Amount: amount, Currency: "THB", Note: note}
	}
	es := []ledger.Entry{
		entry("KBANK", "2026-08-03", ledger.Income, 500000, "Transfer Deposit: From BBL X1234 MISS JANE D+"),
		entry("STRANGER", "2026-08-03", ledger.Income, 500000, "Transfer Deposit: From BBL X1234 MR. SOMEONE ELSE+"), // same digits, not her
		entry("BSPB", "2026-08-03", ledger.Expense, 100, "ИВАНОВ ИВАН ИВАНОВИЧ 40817810000000000002: Перевод"),
		entry("BBL1", "2026-07-04", ledger.Expense, 500000, "TRF TO OTH BK: mPhone"),  // the remembered side, a day later
		entry("BBL2", "2026-08-03", ledger.Expense, 500000, "TRF TO OTH BK: mPhone"),  // the KBANK side
		entry("BBL3", "2026-08-03", ledger.Expense, 500000, "TRF TO OTH BK: mPhone"),  // no side left for it
		entry("BBL4", "2026-07-10", ledger.Expense, 500000, "TRF. PROMPTPAY: mPhone"), // too far from any
		entry("SHOP", "2026-08-03", ledger.Expense, 500000, "PMT FOR GOODS: mPhone"),  // names nobody, pays nobody known
	}
	ids, seen := k.Within(es)
	if got, want := slices.Sorted(maps.Keys(ids)), []string{"BBL1", "BBL2", "BSPB", "KBANK"}; !slices.Equal(got, want) {
		t.Errorf("within the family: %q, want %q", got, want)
	}
	if want := map[string]string{"KBANK": "2026-08-03 income 500000 THB", "BSPB": "2026-08-03 expense 100 THB"}; !maps.Equal(seen, want) {
		t.Errorf("to remember: %q, want %q", seen, want)
	}
}

// TestTransferKeyStable: transferKey is stored in the synced cell family/transfers and read by other app
// versions, so its value is frozen. pairs reads a stored literal key back.
func TestTransferKeyStable(t *testing.T) {
	e := ledger.Entry{ID: "KBANK", Date: "2026-08-03", Kind: ledger.Income, Amount: 500000, Currency: "THB"}
	const key = "2026-08-03 income 500000 THB"
	if got := transferKey(e); got != key {
		t.Errorf("transferKey = %q, want %q", got, key)
	}
	other := e
	other.Date, other.Kind = "2026-08-04", ledger.Expense
	if !pairs(other, key) {
		t.Errorf("pairs did not read the stored key %q", key)
	}
	if pairs(other, "2026-08-04 expense 500000 THB") {
		t.Errorf("pairs matched the same kind")
	}
	if pairs(other, "2026-08-06 income 500000 THB") {
		t.Errorf("pairs matched dates more than a day apart")
	}
}
