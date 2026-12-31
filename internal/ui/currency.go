package ui

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"greedster/internal/ledger"
)

// mainCurrency is the one the family on screen counts its totals in; reload sets it.
var mainCurrency = "RUB"

// currencies are those of ledger.Currencies: the sign of each and how a search names it, folded. The baht has no sign:
// no font of the app draws it.
var currencies = map[string]struct{ sign, words string }{
	"RUB": {"₽", `₽|р|руб\p{L}*|rub`},
	"USD": {"$", `\$|долл\p{L}*|dollars?|usd`},
	"EUR": {"€", `€|евро|euros?|eur`},
	"CZK": {"Kč", `kč|крон[аы]?|crowns?|korunas?|czk`},
	"THB": {"", `฿|бат(?:а|ы|ов)?|bahts?|thb`},
	"PHP": {"₱", `₱|песо|pesos?|php`},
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
	words := cmp.Or(currencies[mainCurrency].words, strings.ToLower(mainCurrency))
	return regexp.MustCompile(`(?:^|\s)((?:не|not|no)\s+)?(больше|более|свыше|дороже|от|меньше|менее|дешевле|до|over|above|more\s+than|at\s+least|from|to|under|below|less\s+than|at\s+most|up\s+to|>=|<=|>|<)(?:\s+чем)?\s*(\d{1,3}(?:(?:\s+|[.,])\d{3})+(?:[.,]\d{1,2})?|\d+(?:[.,]\d{1,2})?)\s*(к|k|тыс\p{L}*)?\s*(` + words + `)?\.?(?:\s|$)`)
}
