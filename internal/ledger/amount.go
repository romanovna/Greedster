package ledger

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

var ErrBadAmount = errors.New("amount must be a positive number with at most 2 decimals")

// Format is how a language writes money: RU "12 345,67", EN "12,345.67".
type Format struct{ Group, Decimal string }

var (
	RU = Format{Group: " ", Decimal: ","}
	EN = Format{Group: ",", Decimal: "."}
)

// Parse reads an amount typed in this format into minor units. Spaces are always ignored.
// RU takes "," or "." as the decimal mark. EN takes "," only between groups of 3 digits,
// so "1,5" is an error rather than 15.
func (f Format) Parse(s string) (int64, error) {
	s = strings.Join(strings.Fields(s), "")
	if f == EN {
		whole, _, _ := strings.Cut(s, ".")
		if groups := strings.Split(whole, ","); len(groups) > 1 {
			for i, g := range groups {
				if len(g) != 3 && !(i == 0 && len(g) > 0 && len(g) < 3) {
					return 0, ErrBadAmount
				}
			}
			s = strings.ReplaceAll(s, ",", "")
		}
	} else {
		s = strings.Replace(s, ",", ".", 1)
	}
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 2 || whole == "" || len(whole) > 12 || !digits(whole) || !digits(frac) {
		return 0, ErrBadAmount
	}
	n, err := strconv.ParseInt(whole+frac+"00"[len(frac):], 10, 64)
	if err != nil || n == 0 {
		return 0, ErrBadAmount
	}
	return n, nil
}

func digits(s string) bool { return strings.Trim(s, "0123456789") == "" }

// maxAmount is the largest amount Parse accepts: 12 digits and 2 decimals. A larger one came from a broken peer.
const maxAmount = 99_999_999_999_999

// Money rounds to minor units and prints like Amount. A total no int64 can hold prints as a dash:
// converting it would give MinInt64 on amd64.
func (f Format) Money(x float64) string {
	if math.IsNaN(x) || math.Abs(x) >= 9e16 {
		return "—"
	}
	return f.Amount(int64(math.Round(x * 100)))
}

// Amount prints minor units, e.g. RU "12 345,67". Any int64, MinInt64 included.
func (f Format) Amount(n int64) string {
	sign, u := "", uint64(n)
	if n < 0 {
		sign, u = "-", -u // two's complement: right for MinInt64 too, where -n would overflow
	}
	s := strconv.FormatUint(u/100, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + f.Group + s[i:]
	}
	return fmt.Sprintf("%s%s%s%02d", sign, s, f.Decimal, u%100)
}
