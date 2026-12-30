package receipt

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// Network runs a neural network on a picture of 3 colour planes, each h by w, and gives its output with the output's shape.
type Network func(input []float32, h, w int) (output []float32, shape []int, err error)

// Script reads lines printed in one alphabet, and in Latin letters and digits.
type Script struct {
	Read    Network
	Letters []string       // what each class of the output after the first, blank one stands for
	Own     *regexp.Regexp // words no other script has
}

// Reader reads the text in pictures. The script of a receipt is not known before it is read, so each picture is read in
// the next one of Scripts, until one of them finds words of its own: the next picture is of the same receipt. Two scripts
// that both read a receipt in Latin letters go on in turn, as they hardly misread a number alike.
type Reader struct {
	Find    Network // where the text is
	Scripts []Script
	turn    int
	total   float64 // how far down the last picture its total was, as a part of the height; 0 for none
}

// Lines gives the text of a receipt line by line, top to bottom, as much of it as FromLines needs. A "?" stands for a digit
// that is not clear and for what the edge of the picture cuts off: an amount without it would look as good as the right one.
//
// Reading takes most of the time, over 2 s for all of a long receipt on a phone, so words come first, those likely to name
// the total before the others, and a picture where none does is done. Then come the lines of the total, and of the rest what
// may tell the date. After a picture with a total only the part around it is read of the next one, to see whether that says
// the same.
func (r *Reader) Lines(picture *image.Gray) (lines []string, err error) {
	size := picture.Rect.Size()
	scale := 1600 / float64(max(size.X, size.Y))
	if at := int(r.total * float64(size.Y)); at > 0 {
		r.total = 0
		for _, part := range []int{24, 12} { // the hand has moved a little, or more
			around := image.Rect(0, at-size.Y/part, size.X, at+size.Y/part).Add(picture.Rect.Min)
			lines, _, err = r.read(picture.SubImage(around).(*image.Gray), scale, false)
			if _, clear := FromLines(lines, ""); clear || err != nil {
				break
			}
		}
		return lines, err
	}

	lines, at, err := r.read(picture, scale, true)
	if _, clear := FromLines(lines, ""); clear {
		r.total = at / float64(size.Y)
	}
	if !slices.ContainsFunc(lines, r.Scripts[r.turn%len(r.Scripts)].Own.MatchString) {
		r.turn++
	}
	return lines, err
}

// read gives the lines of the picture and how far down the total is. Without dates it reads only the lines of a total to
// their end.
func (r *Reader) read(picture *image.Gray, scale float64, dates bool) (texts []string, at float64, err error) {
	boxes, tilt, err := r.find(picture, scale)
	if err != nil {
		return nil, 0, err
	}
	lines := inLines(boxes, tilt)

	script := r.Scripts[r.turn%len(r.Scripts)]
	total, strongest, russian := 0, 0, false
	for pass := range 3 {
		var words []*box
		for _, l := range lines {
			if pass == 0 {
				words = append(words, l[0])
			} else if goods.MatchString(l[0].text) == (pass == 2) {
				words = append(words, l[1:max(1, len(l)-1)]...) // the last one of several is an amount
			}
		}
		if err := each(words, func(b *box) (err error) {
			b.text, err = script.read(picture, b.head(), false)
			return err
		}); err != nil {
			return nil, 0, err
		}
		for i, l := range lines {
			if strength, currency := namesTotal(text(l)); strength > 0 {
				russian = russian || currency == "RUB"
				if strength >= strongest {
					total, strongest = i, strength
				}
			}
		}
		if strongest > 1 {
			break
		}
	}
	var more []*box
	for i, l := range lines {
		if strength, _ := namesTotal(text(l)); strength > 0 {
			lines[i] = joined(l)
			more = append(more, lines[i]...)
		}
	}
	if strongest > 0 && dates {
		for i, l := range lines {
			for _, b := range l {
				if (!russian || (i < 8 || i > total) && b.mayTell(goods.MatchString(l[0].text))) && !slices.Contains(more, b) {
					more = append(more, b)
				}
			}
		}
	}
	if err := each(more, func(b *box) (err error) {
		b.text, err = script.read(picture, *b, true)
		return err
	}); err != nil {
		return nil, 0, err
	}

	for _, l := range lines {
		if t := text(l); t != "" {
			texts = append(texts, t)
		}
	}
	if strongest > 0 {
		at = lines[total][0].y
	}
	return texts, at, nil
}

// inLines puts the boxes in lines, top to bottom, and those of a line left to right.
func inLines(boxes []box, tilt direction) (lines [][]*box) {
	slices.SortFunc(boxes, func(a, b box) int { return cmp.Compare(a.right(tilt), b.right(tilt)) })
	for i := range boxes {
		b := &boxes[i]
		at, least := len(lines), math.Inf(1)
		for i, l := range lines {
			if off := l[len(l)-1].off(*b); off < least {
				at, least = i, off
			}
		}
		if at == len(lines) {
			lines = append(lines, nil)
		}
		lines[at] = append(lines[at], b)
	}
	slices.SortFunc(lines, func(a, b []*box) int { return cmp.Compare(a[0].down(tilt), b[0].down(tilt)) })
	return lines
}

// joined is a line with the boxes that touch made one: small print has gaps in a number that take it apart, and a digit there
// would be read in both.
func joined(line []*box) []*box {
	all := line[:1:1]
	for _, b := range line[1:] {
		a := all[len(all)-1]
		left := direction{a.x - a.length/2*a.along.x, a.y - a.length/2*a.along.y}
		right := direction{b.x + b.length/2*b.along.x, b.y + b.length/2*b.along.y}
		length := math.Hypot(right.x-left.x, right.y-left.y)
		if length >= a.length+b.length {
			all = append(all, b)
			continue
		}
		all[len(all)-1] = &box{x: (left.x + right.x) / 2, y: (left.y + right.y) / 2, length: length, height: max(a.height, b.height),
			along: direction{(right.x - left.x) / length, (right.y - left.y) / length}}
	}
	return all
}

// text is what has been read of a line.
func text(line []*box) string {
	var words []string
	for _, b := range line {
		if b.text != "" {
			words = append(words, b.text)
		}
	}
	return strings.Join(words, " ")
}

// each does what is to be done with every box, five at once: each on one core, they take a phone half the time that one
// by one on four cores do.
func each(boxes []*box, do func(*box) error) error {
	var working sync.WaitGroup
	errs, free := make([]error, len(boxes)), make(chan struct{}, 5)
	for i, b := range boxes {
		free <- struct{}{}
		working.Go(func() {
			errs[i] = do(b)
			<-free
		})
	}
	working.Wait()
	return errors.Join(errs...)
}

// direction is a unit vector along a line of text.
type direction struct{ x, y float64 }

// box is a rectangle around some words, turned along them.
type box struct {
	x, y           float64 // centre
	along          direction
	length, height float64
	core           float64 // the height the network marked, without the edges of the letters
	text           string
}

// right and down are where the box is for someone who reads in the direction.
func (b box) right(d direction) float64 { return b.x*d.x + b.y*d.y }
func (b box) down(d direction) float64  { return b.y*d.x - b.x*d.y }

// off is how far next is from going on with the line of b, infinite if it is on another line. Paper curls, so a line is
// taken for an arc: from b to next it runs in the mean of their directions.
func (b box) off(next box) float64 {
	mean := direction{b.along.x + next.along.x, b.along.y + next.along.y}
	off := math.Abs(next.down(mean)-b.down(mean)) / math.Hypot(mean.x, mean.y)
	if off > min(b.height, next.height)/2 {
		return math.Inf(1)
	}
	return off
}

// head is the beginning of a long box, enough for the words that name a total.
func (b box) head() box {
	if most := 6 * b.height; b.length > most {
		b.x, b.y, b.length = b.x-(b.length-most)/2*b.along.x, b.y-(b.length-most)/2*b.along.y, most
	}
	return b
}

// goods is the beginning of a line with a number first, hardly ever the total's.
var goods = regexp.MustCompile(`^[^\pL\d]*\d`)

// tells is the beginning of a date, or of the words for goods returned.
var tells = regexp.MustCompile(`\d[./-]\d|` + anyOf("ВОЗВРАТ").String())

// mayTell is whether the rest of a box on a Russian receipt is worth reading: one that begins like a date, or an unread one
// as long as a date in a line of no goods.
func (b box) mayTell(goods bool) bool {
	return b.text == "" && b.length > 3*b.height && !goods || b.head() != b && tells.MatchString(fold(b.text))
}

// apart gives the lines in b, a box tall for the usual one: the network takes two that nearly touch for one, and then reads
// neither. Little ink lies between two lines, and through the middle of tall letters there is enough of it.
func (b box) apart(p *image.Gray, usual float64) []box {
	if b.height < 1.5*usual {
		return []box{b}
	}
	h, w := int(b.height), max(int(b.length), 2)
	grey, ink := b.cut(p, h, w, 0, 1), make([]float64, h)
	for y := range h {
		for x := 1; x < w; x++ {
			ink[y] += math.Abs(float64(grey[y*w+x] - grey[y*w+x-1]))
		}
	}
	edge := int((b.height - b.core) / 2)
	core := slices.Sorted(slices.Values(ink[edge : h-edge]))
	blank := .65 * core[len(core)/2]
	var lines []box
	for top := 0; top < h; top++ {
		bottom := top
		for bottom < h && ink[bottom] >= blank {
			bottom++
		}
		v, tall := float64(top+bottom-h)/2, float64(bottom-top)
		if tall > usual/4 && math.Abs(v) < b.core/2 { // the rest are edges of the lines above and below
			lines = append(lines, box{x: b.x - v*b.along.y, y: b.y + v*b.along.x, along: b.along, length: b.length, height: 1.6 * tall})
		}
		top = bottom
	}
	if len(lines) < 2 {
		return []box{b}
	}
	return lines
}

// cut reads the box out of the picture as the input of a network, h by w. Beyond the edge of the picture its last pixels
// go on.
func (b box) cut(p *image.Gray, h, w int, mean, spread float64) []float32 {
	size := p.Rect.Size()
	at := func(x, y int) float64 {
		return float64(p.Pix[min(max(y, 0), size.Y-1)*p.Stride+min(max(x, 0), size.X-1)])
	}
	plane := make([]float32, 0, 3*h*w)
	for i := range h {
		v := ((float64(i)+.5)/float64(h) - .5) * b.height
		for j := range w {
			u := ((float64(j)+.5)/float64(w) - .5) * b.length
			x, y := b.x+u*b.along.x-v*b.along.y-.5, b.y+u*b.along.y+v*b.along.x-.5
			x0, y0 := math.Floor(x), math.Floor(y)
			fx, fy, xi, yi := x-x0, y-y0, int(x0), int(y0)
			top := at(xi, yi)*(1-fx) + at(xi+1, yi)*fx
			bottom := at(xi, yi+1)*(1-fx) + at(xi+1, yi+1)*fx
			plane = append(plane, float32(((top*(1-fy)+bottom*fy)/255-mean)/spread))
		}
	}
	return append(append(plane, plane...), plane...)
}

// find gives the boxes of text in the picture and the direction most of it runs in.
func (r *Reader) find(p *image.Gray, scale float64) (boxes []box, tilt direction, err error) {
	size := p.Rect.Size()
	h, w := (int(float64(size.Y)*scale)+31)/32*32, (int(float64(size.X)*scale)+31)/32*32 // the network wants blocks of 32
	whole := box{x: float64(w) / scale / 2, y: float64(h) / scale / 2, along: direction{1, 0}, length: float64(w) / scale, height: float64(h) / scale}
	seen, shape, err := r.Find(whole.cut(p, h, w, .449, .226), h, w)
	if err != nil {
		return nil, tilt, err
	}
	if len(seen) != h*w {
		return nil, tilt, fmt.Errorf("the map of text is %v for a picture of %d by %d", shape, h, w)
	}

	type region struct {
		pixels []int
		a, b   float64 // second moments: the vector (a, b) points at twice the angle of the text
	}
	var regions []region
	var all region
	for i := range seen {
		if seen[i] <= .3 {
			continue
		}
		g, sum, cx, cy := region{pixels: []int{i}}, float64(seen[i]), 0., 0.
		seen[i] = 0
		for k := 0; k < len(g.pixels); k++ {
			x, y := g.pixels[k]%w, g.pixels[k]/w
			cx, cy = cx+float64(x), cy+float64(y)
			for ny := max(y-1, 0); ny <= min(y+1, h-1); ny++ {
				for nx := max(x-1, 0); nx <= min(x+1, w-1); nx++ {
					if n := ny*w + nx; seen[n] > .3 {
						sum += float64(seen[n])
						seen[n] = 0
						g.pixels = append(g.pixels, n)
					}
				}
			}
		}
		n := float64(len(g.pixels))
		if sum/n < .6 {
			continue
		}
		spread := 0. // so that one long word along the edge does not turn the rest: each region counts by its size
		for _, i := range g.pixels {
			dx, dy := float64(i%w)-cx/n, float64(i/w)-cy/n
			g.a += dx*dx - dy*dy
			g.b += 2 * dx * dy
			spread += dx*dx + dy*dy
		}
		if spread > 0 {
			all.a, all.b = all.a+g.a/spread*n, all.b+g.b/spread*n
		}
		regions = append(regions, g)
	}

	toward := func(g region) direction {
		sin, cos := math.Sincos(math.Atan2(g.b, g.a) / 2)
		return direction{cos, sin}
	}
	around := func(g region, d direction) box {
		left, right, top, bottom := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, i := range g.pixels {
			x, y := float64(i%w)+.5, float64(i/w)+.5
			u, v := x*d.x+y*d.y, y*d.x-x*d.y
			left, right, top, bottom = min(left, u), max(right, u), min(top, v), max(bottom, v)
		}
		u, v := (left+right)/2, (top+bottom)/2
		return box{x: u*d.x - v*d.y, y: u*d.y + v*d.x, along: d, length: right - left + 1, height: bottom - top + 1}
	}
	tilt = toward(all)
	for _, g := range regions {
		b := around(g, toward(g))
		if b.length < 3*b.height { // too short to tell its own direction
			b = around(g, tilt)
		}
		across := math.Abs(b.along.x*tilt.x+b.along.y*tilt.y) < .8 // as the paper's own print along its edge
		if across || min(b.length, b.height) < 3 {
			continue
		}
		grow := 1.6 * b.length * b.height / (b.length + b.height) // the network marks only the middle of the letters
		boxes = append(boxes, box{x: b.x / scale, y: b.y / scale, along: b.along, length: (b.length + grow) / scale, height: (b.height + grow) / scale, core: b.height / scale})
	}
	heights := make([]float64, len(boxes))
	for i, b := range boxes {
		heights[i] = b.height
	}
	slices.Sort(heights)
	var lines []box
	for _, b := range boxes {
		lines = append(lines, b.apart(p, heights[len(heights)/2])...)
	}
	return lines, tilt, nil
}

var digit = regexp.MustCompile(`[\d?]`)

// read gives the text in the box, with a closer look at a number if asked.
func (s Script) read(p *image.Gray, b box, closer bool) (string, error) {
	if b.height > 1.5*b.length {
		return "", nil
	}
	w := 48 * b.length / b.height
	text, err := s.letters(p, b, w)
	if err != nil || text == "" {
		return "", err
	}
	// The network drops one of two equal digits in narrow print and sees gaps in wide print, so a number is read again with
	// letters as wide as it likes them. Two numbers far apart in one box do not bear it: then fewer digits come out.
	n, digits := utf8.RuneCountInString(strings.ReplaceAll(text, " ", "")), len(digit.FindAllString(text, -1))
	if usual := 25 * float64(n); closer && digits > 2 && digits > n/4 && (usual < .85*w || usual > w/.85) {
		again, err := s.letters(p, b, min(max(usual, w/2), 2*w))
		if err != nil {
			return "", err
		}
		if len(digit.FindAllString(again, -1)) >= digits {
			text = again
		}
	}
	beyond := func(end float64) string {
		x, y := b.x+end*b.along.x, b.y+end*b.along.y
		if x < 0 || y < 0 || x > float64(p.Rect.Dx()) || y > float64(p.Rect.Dy()) {
			return "?"
		}
		return ""
	}
	return beyond(-b.length/2) + text + beyond(b.length/2), nil
}

// letters reads the box as a strip w wide.
func (s Script) letters(p *image.Gray, b box, w float64) (string, error) {
	const h = 48 // what the networks are trained on
	wide := max(h, int(w))
	out, shape, err := s.Read(b.cut(p, h, wide, .5, .5), h, wide)
	if err != nil {
		return "", err
	}
	classes := len(s.Letters) + 2 // the blank, the letters and the space
	if len(shape) != 3 || shape[2] != classes || len(out) != shape[1]*classes {
		return "", fmt.Errorf("the text is %v for %d letters", shape, len(s.Letters))
	}
	var text strings.Builder
	last, sure, began, number := 0, float32(0), 0, false
	end := func() { // of the steps that saw the same letter
		if last == 0 {
			return
		}
		letter := " "
		if last < classes-1 {
			letter = s.Letters[last-1]
		}
		if number = strings.Contains("0123456789", letter); number && sure < .7 {
			letter = "?"
		}
		text.WriteString(letter)
	}
	for step := 0; len(out) > 0; step++ {
		best := 0
		for i, p := range out[:classes] {
			if p > out[best] {
				best = i
			}
		}
		if best != last {
			end()
			last, sure = best, 0
			if best > 0 {
				if number && step-began > 4 { // room for one more: a digit that is not printed or not seen
					text.WriteByte(' ')
				}
				began = step
			}
		}
		sure = max(sure, out[best])
		out = out[classes:]
	}
	end()
	return strings.TrimSpace(text.String()), nil
}
