package receipt

import (
	"cmp"
	"image"
	"slices"
	"strings"

	"greedster/internal/ledger"
)

// Reader reads the text in pictures, one at a time. The script of a receipt is not known before it is read, so each picture
// is read in the next one of Scripts, until one of them finds words of its own: the next picture is of the same receipt. Two
// scripts that both read a receipt in Latin letters go on in turn, as they hardly misread a number alike.
type Reader struct {
	Find    Network // where the text is
	Scripts []Script
	turn    int
}

// Scan is one receipt before the camera. Its pictures are read until two in a row of those with a total agree on it, as a
// misread one hardly comes out the same twice.
type Scan struct {
	Entry ledger.Entry // what the latest picture with a total tells, and once two agree, what they tell together
	Tries int          // how many pictures in a row had some text, without those read only around the total
	total float64      // how far down that picture the total was, as a part of its height; 0 to read all of the next one
}

// Read reads the next picture; true once Entry is what two of them agree on.
func (s *Scan) Read(r *Reader, picture *image.Gray, today string) (agreed bool, err error) {
	lines, err := s.lines(r, picture)
	return err == nil && s.agree(lines, today), err
}

func (s *Scan) agree(lines []string, today string) bool {
	e, ok := fromLines(lines, today)
	if !ok {
		return false
	}
	before := s.Entry
	s.Entry = e
	if e.Amount != before.Amount {
		return false
	}
	// One of the two may have missed the words that tell the currency or that the shop gave the money back.
	s.Entry.Currency = cmp.Or(e.Currency, before.Currency)
	if before.Kind == ledger.Income {
		s.Entry.Kind = ledger.Income
	}
	if e.Date == "" { // the second look is at the total alone
		s.Entry.Date = before.Date
	} else if before.Date != "" && before.Date != e.Date {
		s.Entry.Date = ""
	}
	return true
}

// lines gives the text of the next picture line by line, as much of it as fromLines needs: after a picture with a total only
// the part around it, to see whether that says the same.
func (s *Scan) lines(r *Reader, picture *image.Gray) (found []string, err error) {
	size := picture.Rect.Size()
	scale := 1600 / float64(max(size.X, size.Y))
	if at := int(s.total * float64(size.Y)); at > 0 {
		s.total = 0
		for _, part := range []int{24, 12} { // the hand has moved a little, or more
			around := image.Rect(0, at-size.Y/part, size.X, at+size.Y/part).Add(picture.Rect.Min)
			lines, err := r.read(picture.SubImage(around).(*image.Gray), scale, false)
			found = texts(lines)
			if _, sum, _ := totalOf(found); err != nil || sum != 0 {
				return found, err
			}
		}
		return found, nil
	}

	lines, err := r.read(picture, scale, true)
	if err != nil {
		return nil, err
	}
	found = texts(lines)
	if s.Tries++; len(found) == 0 {
		s.Tries = 0
	}
	if at, sum, _ := totalOf(found); sum != 0 {
		s.total = lines[at][0].y / float64(size.Y)
	}
	if !slices.ContainsFunc(found, r.script().Own.MatchString) {
		r.turn++
	}
	return found, nil
}

func (r *Reader) script() Script { return r.Scripts[r.turn%len(r.Scripts)] }

// read reads the lines of the picture, top to bottom. All of a long receipt takes a phone over 2 s, so a picture where no
// word names the total is dropped after the words. Else the lines of the total are read to their end and, with rest, of the
// others what may tell the date, the currency or that goods were returned.
func (r *Reader) read(picture *image.Gray, scale float64, rest bool) ([][]*box, error) {
	boxes, tilt, err := r.boxes(picture, scale)
	if err != nil {
		return nil, err
	}
	lines := inLines(boxes, tilt)
	if err := r.script().skim(picture, lines); err != nil {
		return nil, err
	}

	total, strength, known := named(lines)
	var worth []*box
	for i, l := range lines {
		if n, _ := namedIn(fold(text(l))); n.strength > 0 {
			lines[i] = joined(l)
			worth = append(worth, lines[i]...)
			continue
		}
		if strength == 0 || !rest {
			continue
		}
		nearEnd := i < 8 || i > total // where receipts have the date
		for _, b := range l {
			cut := b.length > headLength*b.height
			switch {
			case !known,
				cut && returned().MatchString(fold(b.text)),
				nearEnd && cut && dateBegins().MatchString(b.text),
				nearEnd && b.text == "" && b.length > 3*b.height && !ofGoods(l): // unread, and as long as a date
				worth = append(worth, b)
			}
		}
	}
	if err := r.script().readAll(picture, worth, true); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(lines, func(l []*box) bool { return text(l) == "" }), nil
}

var (
	returned    = lazy(anyOf("ВОЗВРАТ"))
	dateBegins  = lazy(`\d[./-]\d`)
	numberFirst = lazy(`^[^\pL\d]*\d`)
)

// ofGoods is for a line with a number first, hardly ever the total's.
func ofGoods(line []*box) bool { return numberFirst().MatchString(line[0].text) }

// skim reads the beginnings of words until some name the total, the likeliest first: the first in each line, then the others,
// those in lines of goods last. The last of several in a line is an amount and waits.
func (s Script) skim(picture *image.Gray, lines [][]*box) error {
	var first, others, goods []*box
	for _, l := range lines {
		first = append(first, l[0])
	}
	if err := s.readAll(picture, first, false); err != nil {
		return err
	}
	for _, l := range lines {
		inner := l[1:max(1, len(l)-1)]
		if ofGoods(l) {
			goods = append(goods, inner...)
		} else {
			others = append(others, inner...)
		}
	}
	for _, next := range [][]*box{others, goods} {
		if _, strength, _ := named(lines); strength > 1 {
			return nil
		}
		if err := s.readAll(picture, next, false); err != nil {
			return err
		}
	}
	return nil
}

// named is the last of the lines whose words name the total the most strongly, how strongly, 0 for not at all, and whether
// any line does it in Russian or Thai: else the currency and the sums of the others are needed to understand it.
func named(lines [][]*box) (at, strength int, known bool) {
	for i, l := range lines {
		n, _ := namedIn(fold(text(l)))
		if n.strength > 0 && n.strength >= strength {
			at, strength = i, n.strength
		}
		known = known || n.currency != ""
	}
	return at, strength, known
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

func texts(lines [][]*box) (all []string) {
	for _, l := range lines {
		all = append(all, text(l))
	}
	return all
}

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
