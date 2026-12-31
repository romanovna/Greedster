package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

// phoneTheme is a theme without scroll bars, which a phone shows only while a finger scrolls. Fyne's own phone mode for tests
// does not build without a phone's headers.
type phoneTheme struct {
	barless
	v fyne.ThemeVariant
}

func (t phoneTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return t.barless.Color(n, t.v)
}

// TestReadmePictures draws the pictures of README.md and README.ru.md into the folder GREEDSTER_README: `task screenshots`.
// The family is made up and the day is pinned, so a picture changes only when its screen does.
func TestReadmePictures(t *testing.T) {
	dir := os.Getenv("GREEDSTER_README")
	if dir == "" {
		t.Skip("GREEDSTER_README names no folder")
	}
	for name, m := range map[string]mood{"minus": moodMinus, "calm": moodCalm, "norm": moodNorm, "plus": moodPlus} {
		behind, head, before := hamster(looks[m])
		if err := os.WriteFile(filepath.Join(dir, "hamster-"+name+".svg"), hamsterSVG(name, 400, 300, behind+head+before).Content(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	test.NewTempApp(t)
	defer func(f func() time.Time) { now, Scan = f, nil }(now)
	now = func() time.Time { return time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local) }
	Scan = func(_ func(int) string, _ func(string) bool, entry func(ledger.Entry), _ func()) {
		entry(ledger.Entry{Kind: ledger.Expense, Amount: 186450, Currency: "RUB", Date: now().Format(time.DateOnly)})
	}
	for i, lang := range languages {
		home := readmeFamily(t, lang.code, i)
		drawAt := func(size fyne.Size, scale float32, v fyne.ThemeVariant, open func(*ui)) *image.NRGBA {
			test.ApplyTheme(t, phoneTheme{v: v})
			w := test.NewWindow(nil)
			defer w.Close()
			w.Canvas().(interface{ SetScale(float32) }).SetScale(scale)
			w.Resize(size)
			open(newUI(w, home))
			w.Resize(size.SubtractWidthHeight(1, 1)) // the test canvas lays out only when resized
			w.Resize(size)
			return framed(w.Canvas().Capture(), v)
		}
		phone := fyne.NewSize(360, 640)
		draw := func(v fyne.ThemeVariant, open func(*ui)) *image.NRGBA { return drawAt(phone, 2, v, open) }
		welcome := func(u *ui, way, name string) {
			firstRun(t, u.w, lang.code)
			pickWay(u.w, way)
			find(u.w.Canvas().Overlays().Top(), func(e *entry) bool { return e.PlaceHolder == tr("Папа, Мама…") }).SetText(name)
		}
		for name, open := range map[string]func(*ui){
			"receipt": func(u *ui) {
				u.addEntry("Продукты")
				test.Tap(find(u.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Icon == theme.MediaPhotoIcon() }))
				u.w.Canvas().Overlays().Add(container.NewWithoutLayout(readmeReceipt(phone, i)))
			},
			"statement": func(u *ui) {
				if err := u.offerStatement(readmeStatement(u.entries)); err != nil {
					t.Fatal(err)
				}
			},
			"search": func(u *ui) { u.search.SetText([]string{"бензин", "fuel"}[i]); u.lookOver(periodYear) },
			"start":  func(u *ui) { welcome(u, "Новая семья", []string{"Аня", "Anna"}[i]) },
			"code": func(u *ui) { // no real one: two strangers who scan the picture would share a family
				words := strings.Repeat("NOTAFAMILYCODE", 4)
				if _, err := ledger.CleanFamilyCode(words); err == nil {
					t.Fatalf("%s is a family code", words)
				}
				u.showQR(words)
			},
			"join": func(u *ui) { welcome(u, "Войти по коду", []string{"Макс", "Max"}[i]) },
		} {
			writePNG(t, filepath.Join(dir, name+"-"+lang.code+".png"), draw(theme.VariantLight, open))
		}
		for name, v := range map[string]fyne.ThemeVariant{"light": theme.VariantLight, "dark": theme.VariantDark} {
			writePNG(t, filepath.Join(dir, "screens-"+lang.code+"-"+name+".png"), beside(
				draw(v, func(*ui) {}),
				draw(v, func(u *ui) { u.showPage(1); u.showSection(sectionCategories) }),
				draw(v, func(u *ui) { u.showPage(1); u.showSection(sectionDays) }),
			))
		}
		computer := drawAt(fyne.NewSize(760, 600), 2, theme.VariantLight, func(u *ui) {
			buttons := container.NewHBox(widget.NewIcon(theme.WindowMinimizeIcon()), widget.NewIcon(theme.WindowMaximizeIcon()), widget.NewIcon(theme.WindowCloseIcon()))
			title := container.NewPadded(container.NewBorder(nil, nil, widget.NewLabel("Greedster"), buttons))
			u.w.SetContent(container.NewBorder(title, nil, nil, nil, u.w.Content()))
		})
		writePNG(t, filepath.Join(dir, "devices-"+lang.code+".png"), beside(computer, drawAt(phone, 1.4, theme.VariantDark, func(*ui) {})))
	}
}

// readmeFamily is a device with two years of a made-up family, whose notes are in language i of languages.
func readmeFamily(t *testing.T, lang string, i int) *ledger.Home {
	t.Helper()
	home, store := testHome(t)
	closeTips(t, home)
	mom, dad := []string{"Аня", "Anna"}[i], []string{"Макс", "Max"}[i]
	for _, err := range []error{home.Set("lang", lang), store.SetTitle([]string{"Дом", "Home"}[i]), store.Set("name", mom)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	r := rand.New(rand.NewPCG(7, 7)) // the same family every time
	today := now().Format(time.DateOnly)
	for m := range 24 {
		month := monthOf(now()).AddDate(0, -m, 0)
		date := func(day int) string { return month.AddDate(0, 0, day-1).Format(time.DateOnly) }
		days := month.AddDate(0, 1, -1).Day()
		for d := 1; d <= days; d++ {
			if err := store.SaveRates(date(d), map[string]float64{"RUB": 81.4, "EUR": 0.86, "THB": 32.1, "PHP": 57.8, "CZK": 21}); err != nil {
				t.Fatal(err)
			}
		}
		add := func(day int, kind, category string, units int, currency, author string, notes ...[2]string) {
			e := ledger.Entry{Kind: kind, Date: date(day), Category: category, Amount: int64(units) * 100, Currency: currency, Author: author}
			if len(notes) > 0 {
				e.Note = notes[r.IntN(len(notes))][i]
			}
			if e.Date > today {
				return
			}
			if _, err := store.Save(e); err != nil {
				t.Fatal(err)
			}
		}
		add(5, ledger.Income, "Зарплата", 78000-m*300, "RUB", mom)
		add(10, ledger.Income, "Зарплата", 92000-m*600, "RUB", dad)
		add(4, ledger.Expense, "Жильё", 42000, "RUB", dad, [2]string{"Аренда", "Rent"})
		add(12, ledger.Expense, "Коммуналка", 7600+r.IntN(2200), "RUB", mom, [2]string{"Свет и вода", "Power and water"})
		for _, w := range []struct {
			times, from, to    int // every month, in whole units
			category, currency string
			author             string
			notes              [][2]string
		}{
			{9, 900, 4800, "Продукты", "RUB", mom, [][2]string{{"Рынок", "Market"}, {"Пекарня", "Bakery"}, {"Супермаркет", "Supermarket"}}},
			{4, 500, 2600, "Кафе и рестораны", "RUB", dad, [][2]string{{"Обед", "Lunch"}, {"Кофе", "Coffee"}, {"Суши", "Sushi"}}},
			{2, 2300, 3100, "Заправка", "RUB", dad, [][2]string{{"Бензин", "Fuel"}}},
			{2, 700, 4200, "Дети", "RUB", mom, [][2]string{{"Игрушки", "Toys"}, {"Школа", "School"}}},
			{2, 900, 3600, "Развлечения", "RUB", dad, [][2]string{{"Кино", "Cinema"}, {"Театр", "Theatre"}}},
			{1, 1500, 6200, "Здоровье", "RUB", mom, [][2]string{{"Аптека", "Pharmacy"}}},
			{1, 12, 40, "Подарки", "EUR", mom, [][2]string{{"Сувениры", "Souvenirs"}}},
		} {
			for n := range w.times { // spread over the month
				day := 1 + (n*days+r.IntN(days))/w.times
				add(day, ledger.Expense, w.category, w.from+r.IntN(w.to-w.from), w.currency, w.author, w.notes...)
			}
		}
	}
	return home
}

// readmeStatement is a month's statement of a bank: six payments are typed already, one is a transfer within the family.
func readmeStatement(typed []ledger.Entry) importer.Statement {
	const holder = "ИВАНОВА АННА ИВАНОВНА"
	st := importer.Statement{Holder: holder, Account: "40817810000000000002"}
	add := func(e ledger.Entry) {
		e.ID, e.Checked = fmt.Sprintf("BANKBANKBANKBA%02d", len(st.Entries)), "import"
		st.Entries = append(st.Entries, e)
	}
	for _, e := range typed {
		if e.Kind == ledger.Expense && len(st.Entries) < 6 {
			add(e)
		}
	}
	e := st.Entries[0]
	for n := range 38 {
		e.Amount, e.Note = int64(700000+n*1000), "SHOP"
		add(e)
	}
	e.Note = holder + " 40817810000000000002: Перевод"
	add(e)
	return st
}

// readmeReceipt is a made-up receipt at the bottom of a screen, with what the app takes from it marked.
func readmeReceipt(screen fyne.Size, i int) fyne.CanvasObject {
	const width, height, gap = 270, 246, 14
	paper := canvas.NewRectangle(color.NRGBA{R: 0xff, G: 0xfc, B: 0xf0, A: 0xff})
	paper.StrokeColor, paper.StrokeWidth = color.NRGBA{R: 0xb8, G: 0xb0, B: 0x98, A: 0xff}, 1
	paper.Resize(fyne.NewSize(width, height+gap)) // its end is below the screen
	out := container.NewWithoutLayout(paper)
	y := float32(gap)
	line := func(left, right string, size float32, marked bool) {
		if marked {
			mark := canvas.NewRectangle(color.NRGBA{R: 0x4a, G: 0x6c, B: 0xf7, A: 0x40})
			mark.CornerRadius = 6
			mark.Move(fyne.NewPos(gap/2, y-3))
			mark.Resize(fyne.NewSize(width-gap, size*1.4+6))
			out.Add(mark)
		}
		for n, s := range []string{left, right} {
			text := newColorText(s, theme.ColorNameForeground)
			text.TextSize, text.TextStyle = size, fyne.TextStyle{Monospace: true, Bold: marked}
			text.Resize(text.MinSize())
			text.Move(fyne.NewPos(gap+float32(n)*(width-2*gap-text.MinSize().Width), y))
			out.Add(text)
		}
		y += size*1.4 + 4
	}
	line([]string{"МАГАЗИН", "SHOP"}[i], "0001", 12, false)
	line([]string{"Дата", "Date"}[i], "21.11.2026", 13, true)
	y += 6
	for _, l := range [][3]string{{"Курица", "Chicken", "612.50"}, {"Сыр", "Cheese", "540.00"}, {"Яблоки", "Apples", "283.00"}, {"Молоко", "Milk", "189.00"}, {"Сливки", "Cream", "162.00"}, {"Хлеб", "Bread", "78.00"}} {
		line(l[i], l[2], 12, false)
	}
	y += 4
	line([]string{"ИТОГ", "TOTAL"}[i], "1864.50", 16, true)
	out.Move(fyne.NewPos((screen.Width-width)/2, screen.Height-height))
	return out
}

// framed rounds the corners of a screen and draws a thin line round it, or a light one melts into a white page.
func framed(screen image.Image, v fyne.ThemeVariant) *image.NRGBA {
	const radius, line = 44, 2
	edge := map[fyne.ThemeVariant]color.NRGBA{theme.VariantLight: {R: 0xc9, G: 0xd1, B: 0xe6, A: 0xff}, theme.VariantDark: {R: 0x3b, G: 0x44, B: 0x70, A: 0xff}}[v]
	b := screen.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), screen, b.Min, draw.Src)
	for y := range b.Dy() {
		for x := range b.Dx() {
			// How deep the pixel's middle lies inside the rounded edge.
			dx := radius - min(float64(x)+.5, float64(b.Dx()-x)-.5)
			dy := radius - min(float64(y)+.5, float64(b.Dy()-y)-.5)
			deep := radius - max(dx, dy)
			if dx > 0 && dy > 0 {
				deep = radius - math.Hypot(dx, dy)
			}
			if deep < line {
				c := edge
				c.A = uint8(255 * min(1, max(0, deep+.5)))
				out.SetNRGBA(x, y, c)
			}
		}
	}
	return out
}

// beside is the pictures in a row, standing on one line, with nothing between them but the page.
func beside(pictures ...*image.NRGBA) *image.NRGBA {
	const gap = 48
	var size image.Point
	for _, p := range pictures {
		size = image.Pt(size.X+p.Bounds().Dx()+gap, max(size.Y, p.Bounds().Dy()))
	}
	out := image.NewNRGBA(image.Rect(0, 0, size.X-gap, size.Y))
	x := 0
	for _, p := range pictures {
		draw.Draw(out, p.Bounds().Add(image.Pt(x, size.Y-p.Bounds().Dy())), p, image.Point{}, draw.Src)
		x += p.Bounds().Dx() + gap
	}
	return out
}

func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
}
