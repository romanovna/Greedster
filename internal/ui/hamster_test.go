package ui

import (
	"fmt"
	"image"
	"image/color"
	"reflect"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"greedster/internal/ledger"
)

func TestMonthMood(t *testing.T) {
	for _, c := range []struct {
		income, expense float64
		goal            int
		want            mood
	}{
		{0, 6093, 20, moodMinus},
		{100, 101, 20, moodMinus},
		{100, 100, 20, moodCalm}, // broke even
		{100, 96, 20, moodCalm},
		{100, 95, 20, moodNorm}, // a twentieth saved
		{100, 81, 20, moodNorm},
		{100, 80, 20, moodPlus}, // the goal reached
		{150000, 52022, 20, moodPlus},
		{100, 0, 20, moodPlus},
		{100, 96, 10, moodCalm}, // next to nothing, whatever the goal
		{100, 90, 10, moodPlus},
		{100, 96, 3, moodPlus}, // a goal under that, as a newer version may offer
		{100, 96, 50, moodCalm},
		{100, 51, 50, moodNorm},
		{100, 50, 50, moodPlus},
	} {
		if got := monthMood(c.income, c.expense, c.goal); got != c.want {
			t.Errorf("monthMood(%v, %v, %v) = %v, want %v", c.income, c.expense, c.goal, got, c.want)
		}
	}
}

// TestMoodSums: a month in one currency is weighed as entered, rate or not; one in several in RUB, an entry whose rate
// is not out yet at the last one before. The forecast's rest of the month before counts its currencies too.
func TestMoodSums(t *testing.T) {
	thb := ledger.Totals{Own: map[string]ledger.Sums{"THB": {Income: 100000, Expense: 150000}}, Missing: 1,
		Guess: ledger.Guess{Income: 2400, Expense: 3600}}
	rubLater := ledger.Totals{Expense: ledger.Money{Main: 500}, Own: map[string]ledger.Sums{"RUB": {Expense: 50000}},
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
	icons := []fyne.Resource{builderIcon()}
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
	drawn := func() image.Image { return d.u.pet.heads.Objects[0].(*picture).image.Image }
	before := drawn()
	if before == nil {
		t.Fatal("the header shows no hamster")
	}
	if d.w.Content().Refresh(); drawn() != before {
		t.Error("a refresh of the window drew the hamster again")
	}
}

// TestPetKeepsItsMoods: a month in another mood draws the hamster once, not at every visit, and it looks the same then.
func TestPetKeepsItsMoods(t *testing.T) {
	test.NewTempApp(t)
	p := newPet(112, 84)
	p.setMood(moodNorm) // as the app does before its first frame
	header := container.NewThemeOverride(p, theme.DefaultTheme())
	w := test.NewTempWindow(t, header)
	w.SetPadded(false)
	layers := func(m mood) [3]image.Image {
		header.Refresh() // it empties Fyne's own cache
		p.setMood(m)
		return [3]image.Image{p.behind.image.Image, p.heads.Objects[0].(*picture).image.Image, p.before.image.Image}
	}
	norm, look := layers(moodNorm), w.Canvas().Capture()
	plus := layers(moodPlus)
	if plus[0] == norm[0] || plus[1] == norm[1] || plus[2] == norm[2] {
		t.Error("another mood shows a layer of the one before")
	}
	if layers(moodNorm) != norm || layers(moodPlus) != plus || layers(moodNorm) != norm {
		t.Error("the hamster was drawn again for a mood it had before")
	}
	if !reflect.DeepEqual(w.Canvas().Capture(), look) {
		t.Error("the hamster looks otherwise in a mood it comes back to")
	}
	w.Resize(fyne.NewSize(448, 84))
	wide := w.Canvas().Capture()
	for x := range 160 {
		if wide.At(x, 70) != wide.At(0, 0) {
			t.Fatalf("in a wide place the hamster is stretched: it reaches %d pixels from the left edge, want 168", x)
		}
	}
	for i, c := range []struct {
		when string
		do   func()
	}{
		{"in another mood", func() { p.setMood(moodPlus) }},
		{"back in the mood it had", func() { p.setMood(moodNorm) }},
		{"after a change of theme", func() { test.ApplyTheme(t, test.NewTheme()) }},
	} {
		scale := i + 2
		w.Canvas().(interface{ SetScale(float32) }).SetScale(float32(scale))
		c.do()
		if px := p.heads.Objects[0].(*picture).image.Image.Bounds().Dx(); px != 112*scale {
			t.Errorf("on a screen of scale %d %s the head is %d pixels wide, want %d", scale, c.when, px, 112*scale)
		}
	}
}

// TestPetReacts: tapped, the hamster in any mood acts it out and then looks as before; a month opened meanwhile shows its
// own mood at once.
func TestPetReacts(t *testing.T) {
	test.NewTempApp(t)
	for _, m := range []mood{moodMinus, moodCalm, moodNorm, moodPlus, moodSleep, moodWork} {
		p := newPet(112, 84)
		p.setMood(m)
		atRest := func(when string, m mood) {
			t.Helper()
			if p.shown() != looks[m] || len(p.heads.Objects) != 1 || p.heads.Position() != (fyne.Position{}) || p.before.Position() != (fyne.Position{}) || p.acting != nil {
				t.Errorf("mood %d %s: looks %v, one of %d heads, at %v; want its own at rest", m, when, p.shown(), len(p.heads.Objects), p.heads.Position())
			}
		}
		atRest("before a tap", m)

		p.acting = p.reaction()
		seen := map[look]bool{}
		moved, wrote := false, false
		for i := range 100 {
			p.acting.Tick(float32(i) / 100)
			seen[p.shown()] = true
			if p.shown() == (look{}) {
				t.Fatalf("mood %d: no head at %d%% of the reaction", m, i)
			}
			moved = moved || p.heads.Position() != fyne.Position{}
			wrote = wrote || p.before.Position() != fyne.Position{}
		}
		if seen[looks[m]] || len(seen) < 2 || !moved || wrote != (m == moodWork) {
			t.Errorf("mood %d: the reaction shows %d looks, moved %t, its hand %t; want two or more of its own, moving, the hand of one at work alone", m, len(seen), moved, wrote)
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
