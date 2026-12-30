package ui

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
	"greedster/internal/receipt"
)

// Scan shows what the phone's camera sees, under hint, and hands read the text of each QR code in view, and lines the
// printed lines of each picture without a code that read takes, until one of the two takes what it gets. lines is nil if
// nobody wants them. failed hears that the camera cannot be used. All three may run off the UI goroutine. nil on a device
// without a scanner; cmd/greedster sets it on Android.
var Scan func(hint string, read func(code string) bool, lines func(lines []string) bool, failed func())

// Share opens the phone's own sheet of apps to send text by. nil on a computer; cmd/greedster sets it on Android.
var Share func(text string)

// scanCode hands got the family code the camera reads. Other QR codes in view are passed by.
func (u *ui) scanCode(got func(code string)) {
	Scan(tr("Наведите камеру на QR-код семьи на другом устройстве"), func(code string) bool {
		family, err := ledger.CleanFamilyCode(code)
		if err != nil {
			return false
		}
		fyne.Do(func() { got(family) })
		return true
	}, nil, u.noCamera(tr("Камера недоступна. Разрешите её для Greedster в настройках телефона или введите код семьи вручную")))
}

// scanReceipt hands got what a receipt in view of the camera tells of, with a hint to check it unless its QR code told.
func (u *ui) scanReceipt(got func(e ledger.Entry, hint string)) {
	var last ledger.Entry // of the latest print with a total: a misread one hardly comes out the same twice in a row
	Scan(tr("Наведите камеру на QR-код чека или на строку с итогом"), func(code string) bool {
		e, ok := receipt.FromQR(code)
		if ok {
			fyne.Do(func() { got(e, "") })
		}
		return ok
	}, func(lines []string) bool {
		e, ok := receipt.FromLines(lines, now().Format(time.DateOnly))
		if !ok {
			return false
		}
		before := last
		if last = e; e.Amount != before.Amount {
			return false
		}
		// One of the two may have missed the words that tell the currency or that the shop gave the money back.
		e.Currency = cmp.Or(e.Currency, before.Currency)
		if before.Kind == ledger.Income {
			e.Kind = before.Kind
		}
		if e.Date == "" { // after a total the reader looks at that alone
			e.Date = before.Date
		} else if before.Date != "" && before.Date != e.Date {
			e.Date = ""
		}
		fyne.Do(func() { got(e, tr("Прочитано с чека, проверьте сумму и дату")) })
		return true
	}, u.noCamera(tr("Камера недоступна. Разрешите её для Greedster в настройках телефона или введите сумму вручную")))
}

// noCamera shows text, what to do without a camera, when a scan finds it has none.
func (u *ui) noCamera(text string) (failed func()) {
	return func() { fyne.Do(func() { u.showError(errors.New(text)) }) }
}

// showQR shows the family code as a QR code for a phone to read.
func (u *ui) showQR(family string) {
	qr := canvas.NewImageFromImage(qrCode(strings.ReplaceAll(family, "-", "")))
	qr.FillMode, qr.ScaleMode = canvas.ImageFillContain, canvas.ImageScalePixels
	qr.SetMinSize(fyne.NewSquareSize(280))
	hint := widget.NewLabel(tr("На новом телефоне выберите «Войти по коду» и нажмите «QR». На уже настроенном нажмите значок камеры в поле «Код семьи»"))
	hint.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustom(fmt.Sprintf(tr("Семья «%s»"), familyName(u.store)), tr("Закрыть"), container.NewBorder(nil, hint, nil, nil, qr), u.w)
	u.showFitted(d)
	u.inSight(d.Hide)
}

// A family code is always 56 letters, so one kind of QR code does: version 3 with error correction M, the smallest that
// holds them, readable with 15% of it lost. The mask is always 0, as a reader takes any.
const (
	qrSide   = 29
	qrMargin = 4 // blank modules a reader needs around it
	qrData   = 44
	qrCheck  = 26     // codewords of error correction, after those of data
	qrFormat = 0x5412 // correction M and mask 0, with their own error correction
)

// qrCode draws the 56 letters of a family code, one pixel a module (ISO/IEC 18004).
func qrCode(text string) *image.Gray {
	const letters = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	var bits []bool
	put := func(value, n int) {
		for n--; n >= 0; n-- {
			bits = append(bits, value>>n&1 == 1)
		}
	}
	put(2, 4) // letters and digits
	put(len(text), 9)
	for pair := range slices.Chunk([]byte(text), 2) {
		put(strings.IndexByte(letters, pair[0])*45+strings.IndexByte(letters, pair[1]), 11)
	}
	put(0, 4)
	put(0, -len(bits)&7)
	for filler := 0xEC; len(bits) < qrData*8; filler ^= 0xEC ^ 0x11 {
		put(filler, 8)
	}
	for _, b := range qrChecks(bits) {
		put(int(b), 8)
	}

	img := image.NewGray(image.Rect(-qrMargin, -qrMargin, qrSide+qrMargin, qrSide+qrMargin))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	var fixed [qrSide][qrSide]bool // the modules that hold no data
	set := func(x, y int, dark bool) {
		fixed[x][y] = true
		img.SetGray(x, y, color.Gray{Y: map[bool]uint8{true: 0, false: 0xFF}[dark]})
	}
	for i := range qrSide { // timing
		set(i, 6, i%2 == 0)
		set(6, i, i%2 == 0)
	}
	// Square rings around a centre, those numbered in light left light.
	rings := func(cx, cy, radius int, light ...int) {
		for x := max(cx-radius, 0); x <= min(cx+radius, qrSide-1); x++ {
			for y := max(cy-radius, 0); y <= min(cy+radius, qrSide-1); y++ {
				set(x, y, !slices.Contains(light, max(x-cx, cx-x, y-cy, cy-y)))
			}
		}
	}
	rings(3, 3, 4, 2, 4)
	rings(qrSide-4, 3, 4, 2, 4)
	rings(3, qrSide-4, 4, 2, 4)
	rings(qrSide-7, qrSide-7, 2, 1)
	for i := range 15 { // the format, twice: around the top left corner, and split between the other two
		dark := qrFormat>>i&1 == 1
		switch { // the timing lines cross at 6
		case i < 6:
			set(8, i, dark)
		case i < 8:
			set(8, i+1, dark)
		case i == 8:
			set(7, 8, dark)
		default:
			set(14-i, 8, dark)
		}
		if i < 8 {
			set(qrSide-1-i, 8, dark)
		} else {
			set(8, qrSide-15+i, dark)
		}
	}
	set(8, qrSide-8, true)

	// The data runs in columns two modules wide from the bottom right corner, up and down by turns.
	at := 0
	for right := qrSide - 1; right > 0; right -= 2 {
		if right == 6 {
			right-- // the timing line has a column to itself
		}
		for i := range 2 * qrSide {
			x, y := right-i%2, i/2
			if (right+1)&2 == 0 {
				y = qrSide - 1 - y
			}
			if fixed[x][y] {
				continue
			}
			dark := at < len(bits) && bits[at]
			at++
			set(x, y, dark != ((x+y)%2 == 0))
		}
	}
	return img
}

// qrChecks is the Reed-Solomon error correction of data: the remainder of its division by the product of (x - 2^i)
// for i below qrCheck, in the field GF(256) that QR codes count in.
func qrChecks(data []bool) []byte {
	times := func(a, b byte) (product byte) {
		for ; b > 0; b >>= 1 {
			if b&1 == 1 {
				product ^= a
			}
			over := a >> 7
			a = a<<1 ^ over*0x1D
		}
		return product
	}
	divisor := make([]byte, qrCheck) // without its leading 1
	divisor[qrCheck-1] = 1
	root := byte(1)
	for range qrCheck {
		for i := range divisor {
			divisor[i] = times(divisor[i], root)
			if i+1 < qrCheck {
				divisor[i] ^= divisor[i+1]
			}
		}
		root = times(root, 2)
	}
	rest := make([]byte, qrCheck)
	for codeword := range slices.Chunk(data, 8) {
		var b byte
		for _, bit := range codeword {
			b <<= 1
			if bit {
				b |= 1
			}
		}
		factor := b ^ rest[0]
		rest = append(rest[1:], 0)
		for i := range rest {
			rest[i] ^= times(divisor[i], factor)
		}
	}
	return rest
}
