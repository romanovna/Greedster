package receipt

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"slices"
)

// Upright is a camera's frame of w by h, each line stride bytes long, turned clockwise by so many quarters.
func Upright(frame []byte, stride, w, h, quarters int) *image.Gray {
	first, right, down := 0, 1, stride // where the picture's first pixel is in the frame, and how far the next ones are
	switch quarters {
	case 1:
		first, right, down = (h-1)*stride, -stride, 1
	case 2:
		first, right, down = (h-1)*stride+w-1, -1, -stride
	case 3:
		first, right, down = w-1, stride, -1
	}
	if quarters%2 == 1 {
		w, h = h, w
	}
	p := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		at := first + y*down
		for i := y * w; i < (y+1)*w; i++ {
			p.Pix[i] = frame[at]
			at += right
		}
	}
	return p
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

// headLength is enough of a box for the words that name a total, in heights of it.
const headLength = 6

// head is the beginning of a long box.
func (b box) head() box {
	if most := headLength * b.height; b.length > most {
		b.x, b.y, b.length = b.x-(b.length-most)/2*b.along.x, b.y-(b.length-most)/2*b.along.y, most
	}
	return b
}

// boxes finds the text in the picture, and the direction most of it runs in.
func (r *Reader) boxes(p *image.Gray, scale float64) (found []box, tilt direction, err error) {
	size := p.Rect.Size()
	h, w := (int(float64(size.Y)*scale)+31)/32*32, (int(float64(size.X)*scale)+31)/32*32 // the network wants blocks of 32
	all := box{x: float64(w) / scale / 2, y: float64(h) / scale / 2, along: direction{1, 0}, length: float64(w) / scale, height: float64(h) / scale}
	marks, err := r.Find(all.cut(p, h, w, .449, .226), h, w)
	if err != nil {
		return nil, tilt, err
	}
	if len(marks) != h*w {
		return nil, tilt, fmt.Errorf("%d marks of text for a picture of %d by %d", len(marks), h, w)
	}

	regions := regionsOf(marks, w)
	var a, b float64
	for _, g := range regions { // each counts by its size, so that one long word along the edge does not turn the rest
		x, y := g.axis()
		a, b = a+x*float64(len(g)), b+y*float64(len(g))
	}
	tilt = toward(a, b)

	var heights []float64
	for _, g := range regions {
		b := g.box(toward(g.axis()))
		if b.length < 3*b.height { // too short to tell its own direction
			b = g.box(tilt)
		}
		across := math.Abs(b.along.x*tilt.x+b.along.y*tilt.y) < .8 // as the paper's own print along its edge
		if across || min(b.length, b.height) < 3 {
			continue
		}
		grow := 1.6 * b.length * b.height / (b.length + b.height) // the network marks only the middle of the letters
		found = append(found, box{x: b.x / scale, y: b.y / scale, along: b.along, length: (b.length + grow) / scale, height: (b.height + grow) / scale, core: b.height / scale})
		heights = append(heights, (b.height+grow)/scale)
	}
	slices.Sort(heights)
	var lines []box
	for _, b := range found {
		lines = append(lines, b.apart(p, heights[len(heights)/2])...)
	}
	return lines, tilt, nil
}

// region is the pixels of one piece of text.
type region []image.Point

// regionsOf puts marks that touch together, w of them in a row, and clears them. PaddleOCR has the same bounds: a pixel is
// text above .3, and a region with .6 on average.
func regionsOf(marks []float32, w int) (found []region) {
	h := len(marks) / w
	for i := range marks {
		if marks[i] <= .3 {
			continue
		}
		g, sum := region{image.Pt(i%w, i/w)}, float64(marks[i])
		marks[i] = 0
		for k := 0; k < len(g); k++ {
			for y := max(g[k].Y-1, 0); y <= min(g[k].Y+1, h-1); y++ {
				for x := max(g[k].X-1, 0); x <= min(g[k].X+1, w-1); x++ {
					if n := y*w + x; marks[n] > .3 {
						sum += float64(marks[n])
						marks[n] = 0
						g = append(g, image.Pt(x, y))
					}
				}
			}
		}
		if sum/float64(len(g)) >= .6 {
			found = append(found, g)
		}
	}
	return found
}

// axis is a vector at twice the angle the region runs at, as its two ends are one direction there: 1 long for a line, 0 for
// a circle.
func (g region) axis() (x, y float64) {
	var cx, cy, spread float64
	for _, p := range g {
		cx, cy = cx+float64(p.X), cy+float64(p.Y)
	}
	n := float64(len(g))
	for _, p := range g {
		dx, dy := float64(p.X)-cx/n, float64(p.Y)-cy/n
		x, y, spread = x+dx*dx-dy*dy, y+2*dx*dy, spread+dx*dx+dy*dy
	}
	if spread == 0 {
		return 0, 0
	}
	return x / spread, y / spread
}

// toward is the direction of an axis.
func toward(x, y float64) direction {
	sin, cos := math.Sincos(math.Atan2(y, x) / 2)
	return direction{cos, sin}
}

// box is the rectangle around the region, turned along d.
func (g region) box(d direction) box {
	left, right, top, bottom := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, p := range g {
		at := box{x: float64(p.X) + .5, y: float64(p.Y) + .5}
		u, v := at.right(d), at.down(d)
		left, right, top, bottom = min(left, u), max(right, u), min(top, v), max(bottom, v)
	}
	u, v := (left+right)/2, (top+bottom)/2
	return box{x: u*d.x - v*d.y, y: u*d.y + v*d.x, along: d, length: right - left + 1, height: bottom - top + 1}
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
	middle := slices.Sorted(slices.Values(ink[edge : h-edge]))
	blank := .65 * middle[len(middle)/2]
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
