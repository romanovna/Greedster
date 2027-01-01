package ui

import (
	"fmt"
	"math"
	"strings"

	"fyne.io/fyne/v2"
)

// mood is how the hamster looks: by the month's balance, or by what sync is doing.
type mood int

const (
	moodMinus   mood = iota // spent more than came in: thin and sad, one coin left
	moodCalm                // saved next to nothing, under a twentieth of income: neither sad nor glad, one coin
	moodNorm                // saved less than the family's goal: winks over a few coins
	moodPlus                // reached the goal: fat, laughs over a heap of them
	moodSleep               // nothing entered this month, or several currencies and an entry with no rate at all: asleep, no coins
	moodWork                // a quarter not closed yet: does its books, glasses on
	moodWorried             // sync stopped, or a device runs another version
)

// monthMood is the hamster for a month that took in income and spent expense, in one currency, in a family that means to
// save goal percent of its income.
func monthMood(income, expense float64, goal int) mood {
	switch saved := income - expense; {
	case saved < 0:
		return moodMinus
	case saved >= income*float64(goal)/100:
		return moodPlus
	case saved < income/20: // broke even, more or less: nothing to wink about
		return moodCalm
	}
	return moodNorm
}

// Colours of Icon.svg; the hamster keeps them in both themes, like the icon.
const (
	hamFur   = "#e59450"
	hamShade = "#cf7a36" // the fur's edge
	hamCream = "#fff6ea"
	hamPink  = "#f7a8a0"
	hamCheek = "#ffc9c9"
	hamInk   = "#1d2129"
	hamNose  = "#f06595"
	hamGold  = "#fcc419"
	hamRim   = "#f59f00"
	hamEdge  = "#e67700"
	hamShine = "#ffe066"
	hamSleep = "#a5b8ff" // seen on the header's blue and on a white card
	hamDrop  = "#74c0fc"
)

type point struct{ x, y float64 }

// band fills a quadratic curve from p0 over control c to p1, t thick with round ends.
// It stands in for a stroked path: Fyne keeps stroke widths in raw pixels when it scales an SVG down.
func band(p0, c, p1 point, t float64, fill string) string {
	const n = 14
	var left, right []point
	for i := range n + 1 {
		s := float64(i) / n
		u := 1 - s
		p := point{u*u*p0.x + 2*u*s*c.x + s*s*p1.x, u*u*p0.y + 2*u*s*c.y + s*s*p1.y}
		dx, dy := 2*u*(c.x-p0.x)+2*s*(p1.x-c.x), 2*u*(c.y-p0.y)+2*s*(p1.y-c.y)
		l := math.Hypot(dx, dy)
		if l == 0 {
			l = 1
		}
		nx, ny := -dy/l*t/2, dx/l*t/2
		left = append(left, point{p.x + nx, p.y + ny})
		right = append(right, point{p.x - nx, p.y - ny})
	}
	var b strings.Builder
	b.WriteString(`<path d="M`)
	for i, p := range append(left, reverse(right)...) {
		if i > 0 {
			b.WriteString("L")
		}
		fmt.Fprintf(&b, "%.1f %.1f", p.x, p.y)
	}
	fmt.Fprintf(&b, `Z" fill="%s"/>`, fill)
	return b.String() + circle(p0.x, p0.y, t/2, fill) + circle(p1.x, p1.y, t/2, fill)
}

func reverse(p []point) []point {
	out := make([]point, len(p))
	for i, q := range p {
		out[len(p)-1-i] = q
	}
	return out
}

// bar is a straight band.
func bar(x0, y0, x1, y1, t float64, fill string) string {
	return band(point{x0, y0}, point{(x0 + x1) / 2, (y0 + y1) / 2}, point{x1, y1}, t, fill)
}

// ring is a circle of radius out with a hole of radius in, whose outline runs the other way: Fyne knows no evenodd.
func ring(x, y, out, in float64, fill string) string {
	half := func(r float64, way int) string { // two arcs round, from the left
		return fmt.Sprintf("M%.1f %.1fA%.1f %.1f 0 1 %d %.1f %.1fA%.1f %.1f 0 1 %d %.1f %.1fZ", x-r, y, r, r, way, x+r, y, r, r, way, x-r, y)
	}
	return fmt.Sprintf(`<path d="%s%s" fill="%s"/>`, half(out, 1), half(in, 0), fill)
}

func circle(x, y, r float64, fill string) string {
	return fmt.Sprintf(`<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s"/>`, x, y, r, fill)
}

func ellipse(x, y, rx, ry float64, fill string) string {
	return fmt.Sprintf(`<ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f" fill="%s"/>`, x, y, rx, ry, fill)
}

// look is how the hamster is drawn.
type look struct {
	full, slim           float64 // how full its cheeks are and how wide its skull is
	pose                 string  // lies, stands by its last coin, behind coins: few, heap, or writes in its ledger
	eyes, mouth          string  // eyes: dots, wink, other (the other eye winks), happy, big, gold, shut; mouth: smile, open, sad, oh, flat, still
	brows, drop, zzz     bool
	glasses              bool
	tears, hearts, coins int // how far they have come, 1 or 2: a tear down the cheek, hearts and coins up beside the head; 0 without
}

var looks = map[mood]look{
	moodMinus:   {full: 0.1, slim: 0.84, pose: "stands", eyes: "dots", mouth: "sad", brows: true},
	moodCalm:    {full: 0.45, slim: 0.93, pose: "stands", eyes: "dots", mouth: "flat"},
	moodNorm:    {full: 0.8, slim: 1, pose: "few", eyes: "wink", mouth: "smile"},
	moodPlus:    {full: 1.5, slim: 1, pose: "heap", eyes: "happy", mouth: "open"},
	moodSleep:   {full: 0.8, slim: 1, pose: "lies", eyes: "shut", mouth: "still", zzz: true},
	moodWork:    {full: 0.8, slim: 1, pose: "writes", eyes: "dots", mouth: "still", glasses: true},
	moodWorried: {full: 0.8, slim: 0.9, eyes: "dots", mouth: "oh", brows: true, drop: true},
}

// tilted is an ellipse turned by deg.
func tilted(x, y, rx, ry, deg float64, fill string) string {
	return fmt.Sprintf(`<ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f" fill="%s" transform="rotate(%.0f %.1f %.1f)"/>`, x, y, rx, ry, fill, deg, x, y)
}

// placed puts what is drawn round 0, 0 at x, y, k times as big and turned by deg.
func placed(x, y, k, deg float64, shapes string) string {
	sin, cos := math.Sincos(deg * math.Pi / 180)
	return fmt.Sprintf(`<g transform="matrix(%.4f %.4f %.4f %.4f %.1f %.1f)">%s</g>`, k*cos, k*sin, -k*sin, k*cos, x, y, shapes)
}

func paw(x, y, deg float64) string {
	return tilted(x, y, 17, 13, deg, hamShade) + tilted(x, y, 14.5, 10.5, deg, hamFur)
}

// goldCoin is a coin with a star, facing the viewer, its edge seen below.
func goldCoin(x, y, r, deg float64) string {
	var star strings.Builder
	for i := range 10 {
		to, l := "L", 0.52*r
		if i == 0 {
			to = "M"
		} else if i%2 == 1 {
			l *= 0.46
		}
		sin, cos := math.Sincos(deg*math.Pi/180 + float64(i)*math.Pi/5)
		fmt.Fprintf(&star, "%s%.1f %.1f", to, x+l*sin, y-l*cos)
	}
	return circle(x, y+0.16*r, r, hamEdge) + circle(x, y, r, hamRim) + circle(x, y, 0.84*r, hamShine) + circle(x+0.03*r, y+0.05*r, 0.78*r, hamGold) +
		fmt.Sprintf(`<path d="%sZ" fill="%s"/>`, star.String(), hamRim) +
		band(point{x - 0.64*r, y - 0.16*r}, point{x - 0.58*r, y - 0.56*r}, point{x - 0.2*r, y - 0.64*r}, 0.1*r, "#fff3bf")
}

func goldCoins(r float64, at ...[3]float64) string {
	var b strings.Builder
	for _, c := range at {
		b.WriteString(goldCoin(c[0], c[1], r, c[2]))
	}
	return b.String()
}

// ledgerBook is an open ledger, the third line of its right page still to be written, beside the coins counted already.
func ledgerBook() string {
	const cover, ink = "#5c7cfa", "#ced4da"
	book := `<path d="M60 218C106 207 162 209 200 223C238 209 294 207 340 218L352 288C298 277 238 279 200 292C162 279 102 277 48 288Z" fill="` + cover + `"/>` +
		`<path d="M73 220C112 211 162 213 198 227L198 283C158 271 108 269 63 279Z" fill="#fff"/><path d="M327 220C288 211 238 213 202 227L202 283C242 271 292 269 337 279Z" fill="#fff"/>`
	for i := range 3 {
		y := 231 + 13*float64(i)
		book += band(point{84 - 3*float64(i), y}, point{130, y - 5}, point{182, y + 7}, 5, ink)
		if i < 2 { // the third it writes now
			book += band(point{218, y + 7}, point{268, y - 5}, point{314 + 3*float64(i), y}, 5, ink)
		}
	}
	return book + goldCoins(21, [3]float64{28, 262, 0}, [3]float64{28, 248, 20}, [3]float64{28, 234, 40})
}

// hamster draws l, 400 by 300, in layers from the back: only the head moves when the hamster reacts, and the hand of one
// that writes.
func hamster(l look) (behind, head, before string) {
	switch l.pose {
	case "lies":
		behind = ellipse(262, 226, 104, 62, hamShade) + ellipse(262, 226, 100, 58, hamFur) + paw(356, 262, 0)
		head = placed(158, 190, 0.98, -6, face(l))
		before = paw(118, 276, 6) + paw(176, 278, -4)
	case "few":
		head = placed(200, 128, 1.08, 0, face(l))
		before = goldCoins(30, [3]float64{172, 240, -14}, [3]float64{230, 242, 10}, [3]float64{88, 264, 8}, [3]float64{314, 262, -10},
			[3]float64{142, 262, 16}, [3]float64{260, 264, -6}, [3]float64{201, 266, 0}) + paw(132, 230, 8) + paw(268, 230, -8)
	case "heap":
		head = placed(200, 107, 0.96, 0, face(l))
		before = goldCoins(30, [3]float64{152, 212, -16}, [3]float64{250, 211, 12}, [3]float64{201, 208, 0},
			[3]float64{98, 238, 10}, [3]float64{304, 240, -12}, [3]float64{148, 242, 6}, [3]float64{254, 238, -8}, [3]float64{202, 240, 14},
			[3]float64{46, 264, -8}, [3]float64{354, 266, 12}, [3]float64{124, 266, -12}, [3]float64{280, 264, 8}, [3]float64{228, 267, -4}, [3]float64{176, 265, 6}, [3]float64{84, 267, 14}, [3]float64{322, 267, -14}) +
			paw(118, 206, 8) + paw(282, 206, -8)
	case "writes":
		behind = ellipse(200, 210, 66, 50, hamShade) + ellipse(200, 210, 62, 46, hamFur) + ellipse(200, 216, 40, 36, hamCream) + ledgerBook() + paw(98, 222, 10)
		head = placed(200, 112, 0.98, 0, face(l))
		pencil := `<path d="M0 0L16 -6L16 6Z" fill="#f3d9b1"/><path d="M0 0L7 -2.6L7 2.6Z" fill="` + hamInk + `"/>` + bar(21, 0, 66, 0, 12, hamGold) + bar(68, 0, 74, 0, 12, hamNose)
		before = placed(222, 263, 1, -58, pencil) + paw(241, 235, -20)
	default:
		behind = ellipse(200, 246, 62, 42, hamShade) + ellipse(200, 246, 58, 38, hamFur) + ellipse(200, 250, 36, 32, hamCream) + paw(168, 246, 20) + paw(232, 246, -20)
		head = placed(200, 134, 1.06, 0, face(l))
		before = goldCoin(322, 264, 24, -14)
	}

	var b strings.Builder
	if l.zzz {
		for _, z := range [][4]float64{{296, 96, 26, 8}, {330, 66, 16, 6}} {
			x, y, w, t := z[0], z[1], z[2], z[3]
			b.WriteString(bar(x, y, x+w, y, t, hamSleep) + bar(x+w, y, x, y+1.15*w, t, hamSleep) + bar(x, y+1.15*w, x+w, y+1.15*w, t, hamSleep))
		}
	}
	switch l.hearts {
	case 1:
		b.WriteString(heart(338, 88, 12))
	case 2:
		b.WriteString(heart(342, 56, 19) + heart(54, 84, 12))
	}
	switch l.coins {
	case 1:
		b.WriteString(goldCoin(58, 110, 13, -10) + goldCoin(344, 104, 13, 12))
	case 2:
		b.WriteString(goldCoin(48, 58, 17, 12) + goldCoin(352, 52, 17, -12))
	}
	return behind, head + b.String(), before
}

// face is the head of l, about 240 wide and 200 high round 0, 0.
func face(l look) string {
	var b strings.Builder
	add := func(shapes ...string) {
		for _, s := range shapes {
			b.WriteString(s)
		}
	}
	w := l.slim
	sides := []float64{-1, 1}
	for _, k := range sides {
		add(circle(k*72*w, -72, 29, hamShade), circle(k*72*w, -72, 25, hamFur), circle(k*70*w, -68, 15, hamPink))
	}
	brow, jaw := 96*w, (104+16*l.full)*w
	fmt.Fprintf(&b, `<path d="M0 -94C%.1f -94 %.1f -62 %.1f -18C%.1f 8 %.1f 60 %.1f 78C%.1f 98 %.1f 98 %.1f 78C%.1f 60 %.1f 8 %.1f -18C%.1f -62 %.1f -94 0 -94Z" fill="%s"/>`,
		58*w, brow-4, brow, jaw+10, jaw+10, jaw-18, jaw-50, 50-jaw, 18-jaw, -jaw-10, -jaw-10, -brow, 4-brow, -58*w, hamFur)
	fmt.Fprintf(&b, `<path d="M-9 -93Q0 -95 9 -93Q9 -40 30 -4L-30 -4Q-9 -40 -9 -93Z" fill="%s"/>`, hamCream)
	add(ellipse(0, 34, 46, 44, hamCream))
	pouch := (52 + 18*l.full) * w
	for _, k := range sides {
		add(ellipse(k*pouch*0.78, 42, (40+12*l.full)*w, 38+5*l.full, hamCream), ellipse(k*(pouch+8), 40, 15, 10, hamCheek))
	}

	const r = 12.0 // of an eye
	dot := func(x float64) string { return circle(x, -10, r, hamInk) + circle(x+4.2, -14.6, 3.8, "#fff") }
	arc := func(x float64) string {
		return band(point{x - 14.4, -5}, point{x, -26}, point{x + 14.4, -5}, 7.5, hamInk)
	}
	eyes := map[string][2]func(float64) string{"wink": {dot, arc}, "other": {arc, dot}, "happy": {arc, arc}}[l.eyes]
	if eyes[0] == nil {
		one := dot
		switch l.eyes {
		case "big":
			one = func(x float64) string { return circle(x, -12, 17, hamInk) + circle(x+6, -18, 6, "#fff") }
		case "gold": // it sees nothing but coins
			one = func(x float64) string { return goldCoin(x, -12, 19, 0) }
		case "shut":
			one = func(x float64) string {
				return band(point{x - 14.4, -12}, point{x, 2}, point{x + 14.4, -12}, 6.6, hamInk)
			}
		}
		eyes = [2]func(float64) string{one, one}
	}
	add(eyes[0](-45*w), eyes[1](45*w))
	if l.brows {
		add(bar(-45*w-16, -32, -45*w+10, -42, 7, hamInk), bar(45*w+16, -32, 45*w-10, -42, 7, hamInk))
	}
	if l.tears > 0 {
		add(drop(-45*w-8, -12+26*float64(l.tears), 0.75))
	}

	if l.drop {
		add(drop(108, -112, 1.4))
	}
	if l.glasses {
		const rim = "#5c7cfa"
		for _, k := range sides {
			add(ring(k*45*w, -9, 32, 26, rim), bar(k*(45*w+31), -14, k*(45*w+48), -20, 6, rim))
		}
		add(band(point{-14, -14}, point{0, -21}, point{14, -14}, 6, rim))
	}

	add(ellipse(0, 14, 10, 7.5, hamNose))
	switch l.mouth {
	case "smile":
		add(band(point{-16, 24}, point{-8, 35}, point{0, 25}, 5, hamInk), band(point{0, 25}, point{8, 35}, point{16, 24}, 5, hamInk))
	case "open": // with two teeth and a tongue
		fmt.Fprintf(&b, `<path d="M-23 22Q0 28 23 22Q20 58 0 58Q-20 58 -23 22Z" fill="%s"/>`, hamInk)
		fmt.Fprintf(&b, `<path d="M-14 51Q0 39 14 51Q8 58 0 58Q-8 58 -14 51Z" fill="%s"/>`, hamNose)
		b.WriteString(`<path d="M-9 24L-0.6 25L-0.6 35L-7 35Q-9 35 -9 33Z" fill="#fff"/><path d="M9 24L0.6 25L0.6 35L7 35Q9 35 9 33Z" fill="#fff"/>`)
	case "sad":
		add(band(point{-13, 33}, point{0, 19}, point{13, 33}, 5, hamInk))
	case "flat":
		add(bar(-10, 29, 10, 29, 5, hamInk))
	case "oh":
		add(ellipse(0, 35, 8, 10, hamInk))
	default:
		add(band(point{-8, 27}, point{0, 33}, point{8, 27}, 5, hamInk))
	}
	return b.String()
}

// drop is a drop of water with its tip at x, y; k is its size.
func drop(x, y, k float64) string {
	return fmt.Sprintf(`<path d="M%.1f %.1fQ%.1f %.1f %.1f %.1fQ%.1f %.1f %.1f %.1fZ" fill="%s"/>`,
		x, y, x+20*k, y+30*k, x, y+42*k, x-20*k, y+30*k, x, y, hamDrop)
}

// heart is a heart about 2.6 r wide round x, y.
func heart(x, y, r float64) string {
	return fmt.Sprintf(`<path d="M%.1f %.1fC%.1f %.1f %.1f %.1f %.1f %.1fC%.1f %.1f %.1f %.1f %.1f %.1fZ" fill="%s"/>`,
		x, y+r, x-2*r, y-0.2*r, x-0.9*r, y-1.5*r, x, y-0.4*r, x+0.9*r, y-1.5*r, x+2*r, y-0.2*r, x, y+r, hamNose)
}

// hamsterIcon is the head alone in mood m, to be told in a row of text.
func hamsterIcon(m mood) fyne.Resource {
	return hamsterSVG(fmt.Sprintf("hamster-%d", m), 264, 264, placed(132, 134, 1, 0, face(looks[m])))
}

// builderIcon is the head in a hard hat, for what it has built: a new version of the app.
func builderIcon() fyne.Resource {
	hat := fmt.Sprintf(`<path d="M-72 -56C-72 -112 -38 -140 0 -140C38 -140 72 -112 72 -56Z" fill="%s"/><path d="M-66 -60C-66 -106 -35 -133 0 -133C35 -133 66 -106 66 -60Z" fill="%s"/>`, hamRim, hamGold) +
		bar(0, -134, 0, -72, 22, hamRim) + bar(0, -134, 0, -72, 15, hamShine) +
		band(point{-86, -52}, point{0, -72}, point{86, -52}, 17, hamRim) + band(point{-84, -54}, point{0, -74}, point{84, -54}, 10, hamShine)
	return hamsterSVG("hamster-builder", 264, 264, placed(132, 154, 0.98, 0, face(look{full: 0.8, slim: 1, eyes: "dots", mouth: "smile"})+hat))
}

// hamsterSVG is what is drawn on a sheet of width by height, as an SVG resource; Fyne caches its raster by name and size.
func hamsterSVG(name string, width, height int, shapes string) fyne.Resource {
	return fyne.NewStaticResource(name+".svg", fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">%s</svg>`, width, height, width, height, shapes))
}
