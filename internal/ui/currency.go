package ui

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"greedster/internal/ledger"
)

// mainCurrency is the one the family on screen counts its totals in; reload sets it.
var mainCurrency = "RUB"

// currencies are those of ledger.Currencies: the sign of each, how a search names it, folded, and a big and a small
// expense in it for the hints. The baht has no sign: no font of the app draws it.
var currencies = map[string]struct {
	sign, words string
	big, small  float64
}{
	"RUB": {"₽", `₽|р|руб\p{L}*|rub`, 10000, 300},
	"USD": {"$", `\$|долл\p{L}*|dollars?|usd`, 100, 5},
	"EUR": {"€", `€|евро|euros?|eur`, 100, 5},
	"CZK": {"Kč", `kč|крон[аы]?|crowns?|korunas?|czk`, 2500, 100},
	"THB": {"", `฿|бат(?:а|ы|ов)?|bahts?|thb`, 5000, 100},
	"PHP": {"₱", `₱|песо|pesos?|php`, 5000, 200},
}

// overBig and underSmall are searches by amount to show as examples, in sums usual for the main currency.
func overBig() string {
	return fmt.Sprintf(tr("больше %s"), tenths(cmp.Or(currencies[mainCurrency].big, currencies["RUB"].big)))
}

func underSmall() string {
	return fmt.Sprintf(tr("до %s"), tenths(cmp.Or(currencies[mainCurrency].small, currencies["RUB"].small)))
}

// mainSign stands after an amount in the main currency: its sign, or its code without one.
func mainSign() string { return cmp.Or(currencies[mainCurrency].sign, mainCurrency) }

func money(x float64) string { return num().Money(x) + " " + mainSign() }
func usd(x float64) string   { return num().Money(x) + " $" }

// dollars is m in USD, empty while none of its entries has a rate, as "0,00 $" beside roubles is false, and with USD as
// the main currency, which says it already.
func dollars(m ledger.Money) string {
	if mainCurrency == "USD" || m.USD == 0 && m.Main != 0 {
		return ""
	}
	return usd(m.USD)
}

// currenciesWith are those to pick from, with c, the one in use, even if only a newer version knows it: left out, a save
// would put an amount in another.
func currenciesWith(c string) []string {
	if slices.Contains(ledger.Currencies, c) {
		return ledger.Currencies
	}
	return append(slices.Clone(ledger.Currencies), c)
}

// amountRE finds a limit in a search: which side, how much and, if named, the main currency. Another's name stays a word.
func amountRE() *regexp.Regexp {
	words, sign := cmp.Or(currencies[mainCurrency].words, strings.ToLower(mainCurrency)), regexp.QuoteMeta(strings.ToLower(mainSign()))
	return regexp.MustCompile(`(?:^|\s)((?:не|not|no)\s+)?(больше|более|свыше|дороже|от|меньше|менее|дешевле|до|over|above|more\s+than|at\s+least|from|to|under|below|less\s+than|at\s+most|up\s+to|>=|<=|>|<)(?:\s+чем)?\s*(?:` + sign + `\s*)?(\d{1,3}(?:(?:\s+|[.,])\d{3})+(?:[.,]\d{1,2})?|\d+(?:[.,]\d{1,2})?)\s*(к|k|тыс\p{L}*)?\s*(` + words + `)?\.?(?:\s|$)`)
}
