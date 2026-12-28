package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"greedster/internal/ledger"
)

func TestMonthMood(t *testing.T) {
	for _, c := range []struct {
		income, expense float64
		want            mood
	}{
		{0, 6093, moodMinus},
		{100, 101, moodMinus},
		{100, 100, moodCalm}, // broke even
		{100, 96, moodCalm},
		{100, 95, moodNorm}, // a twentieth saved
		{100, 81, moodNorm},
		{100, 80, moodPlus}, // a fifth saved
		{150000, 52022, moodPlus},
		{100, 0, moodPlus},
	} {
		if got := monthMood(c.income, c.expense); got != c.want {
			t.Errorf("monthMood(%v, %v) = %v, want %v", c.income, c.expense, got, c.want)
		}
	}
}

// TestMoodSums: a month in one currency is weighed as entered, rate or not; one in several in RUB, an entry whose rate
// is not out yet at the last one before. The forecast's rest of the month before counts its currencies too.
func TestMoodSums(t *testing.T) {
	thb := ledger.Totals{Own: map[string]ledger.Sums{"THB": {Income: 100000, Expense: 150000}}, Missing: 1,
		Guess: ledger.Guess{Income: 2400, Expense: 3600}}
	rubLater := ledger.Totals{Expense: ledger.Money{RUB: 500}, Own: map[string]ledger.Sums{"RUB": {Expense: 50000}},
		Guess: ledger.Guess{Expense: 500}}
	unrated := ledger.Totals{Own: map[string]ledger.Sums{"THB": {Income: 100000}, "RUB": {Expense: 50000}}, Missing: 1,
		Guess: ledger.Guess{Expense: 500, Unrated: 1}}
	for _, c := range []struct {
		name                  string
		t, prev, base         ledger.Totals
		wantIncome, wantSpent float64
	}{
		{"one currency, a rate not out yet", thb, ledger.Totals{}, ledger.Totals{}, 100000, 150000},
		{"the month before spent RUB after this day", thb, rubLater, ledger.Totals{}, 2400, 4100},
		{"the month before spent RUB before this day", thb, rubLater, rubLater, 100000, 150000},
		{"several currencies, no rate before either", unrated, ledger.Totals{}, ledger.Totals{}, 0, 0},
	} {
		if in, out := moodSums(c.t, c.prev, c.base); in != c.wantIncome || out != c.wantSpent {
			t.Errorf("%s: moodSums = %v, %v; want %v, %v", c.name, in, out, c.wantIncome, c.wantSpent)
		}
	}
}

// TestHamsterDraws renders every hamster through Fyne's own SVG path, where strokes, text, scale() and a shifted
// viewBox go wrong, and wants each to cover a good part of its box.
func TestHamsterDraws(t *testing.T) {
	test.NewTempApp(t)
	var icons []fyne.Resource
	for m := range looks {
		icons = append(icons, hamsterIcon(m))
		for _, b := range append(reactions[m], beat{look: looks[m]}) {
			behind, head, before := hamster(b.look)
			icons = append(icons, hamsterSVG(fmt.Sprintf("hamster %v", b.look), 400, 300, behind+head+before))
		}
	}
	for _, r := range icons {
		svg := string(r.Content())
		for _, bad := range []string{"stroke", "<text", "scale(", "fill-rule"} {
			if strings.Contains(svg, bad) {
				t.Errorf("%s uses %q, which Fyne draws wrong", r.Name(), bad)
			}
		}
		if !strings.Contains(svg, `viewBox="0 0 `) {
			t.Errorf("%s: viewBox must start at 0 0", r.Name())
		}

		img := canvas.NewImageFromResource(r)
		img.FillMode = canvas.ImageFillContain
		img.SetMinSize(fyne.NewSize(120, 120))
		w := test.NewWindow(container.NewStack(canvas.NewRectangle(color.Black), img))
		w.SetPadded(false)
		w.Resize(fyne.NewSize(120, 120))
		pic := w.Canvas().Capture()
		painted := 0
		for y := range 120 {
			for x := range 120 {
				if r, g, b, _ := pic.At(x, y).RGBA(); r+g+b > 0x3000 {
					painted++
				}
			}
		}
		if painted < 120*120/5 {
			t.Errorf("%s paints %d of %d pixels", r.Name(), painted, 120*120)
		}
		w.Close()
	}
}

// TestRefreshKeepsPictures: a phone refreshes the whole window when its keyboard opens or closes. Drawing the hamsters
// anew each time makes a tap on Save wait.
func TestRefreshKeepsPictures(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "300"})
	drawn := func() image.Image {
		return test.WidgetRenderer(d.u.pet.heads.Objects[0].(*picture)).Objects()[0].(*canvas.Image).Image
	}
	before := drawn()
	if before == nil {
		t.Fatal("the header shows no hamster")
	}
	if d.w.Content().Refresh(); drawn() != before {
		t.Error("a refresh of the window drew the hamster again")
	}
}

// TestPetReacts: tapped, the hamster in any mood acts it out and then looks as before; a month opened meanwhile shows its
// own mood at once.
func TestPetReacts(t *testing.T) {
	test.NewTempApp(t)
	for _, m := range []mood{moodMinus, moodCalm, moodNorm, moodPlus, moodSleep} {
		p := newPet(112, 84)
		p.setMood(m)
		atRest := func(when string, m mood) {
			t.Helper()
			if p.shown() != looks[m] || len(p.heads.Objects) != 1 || p.heads.Position() != (fyne.Position{}) || p.acting != nil {
				t.Errorf("mood %d %s: looks %v, one of %d heads, at %v; want its own at rest", m, when, p.shown(), len(p.heads.Objects), p.heads.Position())
			}
		}
		atRest("before a tap", m)

		p.acting = p.reaction()
		seen := map[look]bool{}
		moved := false
		for i := range 100 {
			p.acting.Tick(float32(i) / 100)
			seen[p.shown()] = true
			if p.shown() == (look{}) {
				t.Fatalf("mood %d: no head at %d%% of the reaction", m, i)
			}
			moved = moved || p.heads.Position() != fyne.Position{}
		}
		if seen[looks[m]] || len(seen) < 2 || !moved {
			t.Errorf("mood %d: the reaction shows %d looks, moved %t; want two or more of its own, moving", m, len(seen), moved)
		}
		p.acting.Tick(1)
		atRest("after the reaction", m)

		p.acting = p.reaction()
		p.acting.Tick(0.3)
		other := (m + 1) % moodWorried
		p.setMood(other)
		atRest("in another month", other)
	}
}

// shown is how the hamster looks now.
func (p *pet) shown() look {
	for i, o := range p.heads.Objects {
		if o.Visible() {
			return p.looks[i]
		}
	}
	return look{}
}
