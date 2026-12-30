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
}

// Lines gives the text of the picture line by line, top to bottom. A "?" stands for a digit that is not clear and for
// what the edge of the picture cuts off: an amount without it would look as good as the right one.
func (r *Reader) Lines(picture *image.Gray) ([]string, error) {
	boxes, tilt, err := r.find(picture)
	if err != nil {
		return nil, err
	}
	// A receipt has over 100 boxes. Five at once, each on one core, take a phone 2.5 s, and one by one on four cores 4.5 s.
	script := r.Scripts[r.turn%len(r.Scripts)]
	var reading sync.WaitGroup
	errs, free := make([]error, len(boxes)), make(chan struct{}, 5)
	for i := range boxes {
		free <- struct{}{}
		reading.Go(func() {
			boxes[i].text, errs[i] = script.read(picture, boxes[i])
			<-free
		})
	}
	reading.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	slices.SortFunc(boxes, func(a, b box) int { return cmp.Compare(a.right(tilt), b.right(tilt)) })
	var lines [][]box
	for _, b := range boxes {
		if b.text == "" {
			continue
		}
		at, least := len(lines), math.Inf(1)
		for i, l := range lines {
			if off := l[len(l)-1].off(b); off < least {
				at, least = i, off
			}
		}
		if at == len(lines) {
			lines = append(lines, nil)
		}
		lines[at] = append(lines[at], b)
	}
	slices.SortFunc(lines, func(a, b []box) int { return cmp.Compare(a[0].down(tilt), b[0].down(tilt)) })
	texts := make([]string, len(lines))
	for i, l := range lines {
		words := make([]string, len(l))
		for j, b := range l {
			words[j] = b.text
		}
		texts[i] = strings.Join(words, " ")
	}
	if !slices.ContainsFunc(texts, script.Own.MatchString) {
		r.turn++
	}
	return texts, nil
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
func (r *Reader) find(p *image.Gray) (boxes []box, tilt direction, err error) {
	size := p.Rect.Size()
	scale := 1600 / float64(max(size.X, size.Y))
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
		if min(b.length, b.height) < 3 {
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

// read gives the text in the box.
func (s Script) read(p *image.Gray, b box) (string, error) {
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
	if usual := 25 * float64(n); digits > 2 && digits > n/4 && (usual < .85*w || usual > w/.85) {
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
