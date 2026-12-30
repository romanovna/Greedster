package receipt

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"greedster/internal/ledger"
)

// Network runs a neural network on a picture of 3 colour planes, each h by w.
type Network func(input []float32, h, w int) (output []float32, err error)

// Script reads lines printed in one alphabet, and in Latin letters and digits.
type Script struct {
	Read    Network
	Letters []string       // what each class of the output after the first, blank one stands for
	Own     *regexp.Regexp // words no other script has
}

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
func (s *Scan) lines(r *Reader, picture *image.Gray) ([]string, error) {
	size := picture.Rect.Size()
	scale := 1600 / float64(max(size.X, size.Y))
	if at := int(s.total * float64(size.Y)); at > 0 {
		s.total = 0
		var found []string
		for _, part := range []int{24, 12} { // the hand has moved a little, or more
			around := image.Rect(0, at-size.Y/part, size.X, at+size.Y/part).Add(picture.Rect.Min)
			lines, err := r.read(picture.SubImage(around).(*image.Gray), scale, false)
			if err != nil {
				return nil, err
			}
			found = texts(lines)
			if _, sum, _ := totalOf(found); sum != 0 {
				break
			}
		}
		return found, nil
	}

	lines, err := r.read(picture, scale, true)
	if err != nil {
		return nil, err
	}
	found := texts(lines)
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
// word names the total is dropped after the words. Else the lines of the total are read to their end and, if whole, of the
// rest what may tell the date, the currency or that goods were returned.
func (r *Reader) read(picture *image.Gray, scale float64, whole bool) ([][]*box, error) {
	boxes, tilt, err := r.boxes(picture, scale)
	if err != nil {
		return nil, err
	}
	lines := inLines(boxes, tilt)
	if err := r.script().skim(picture, lines); err != nil {
		return nil, err
	}

	total, strength, russian := named(lines)
	var worth []*box
	for i, l := range lines {
		if n, _ := namedIn(fold(text(l))); n.strength > 0 {
			lines[i] = joined(l)
			worth = append(worth, lines[i]...)
			continue
		}
		if strength == 0 || !whole {
			continue
		}
		nearEnd := i < 8 || i > total // where Russian receipts have the date
		for _, b := range l {
			cut := b.length > headLength*b.height
			switch {
			case !russian,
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
	digit       = lazy(`[\d?]`)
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
// any line does it in Russian.
func named(lines [][]*box) (at, strength int, russian bool) {
	for i, l := range lines {
		n, _ := namedIn(fold(text(l)))
		if n.strength > 0 && n.strength >= strength {
			at, strength = i, n.strength
		}
		russian = russian || n.currency == "RUB"
	}
	return at, strength, russian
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

// readAll reads the boxes, all of each or only its head, five at once: each on one core, they take a phone half the time that
// one by one on four cores do.
func (s Script) readAll(picture *image.Gray, boxes []*box, whole bool) error {
	var working sync.WaitGroup
	errs, free := make([]error, len(boxes)), make(chan struct{}, 5)
	for i, b := range boxes {
		free <- struct{}{}
		working.Go(func() {
			b.text, errs[i] = s.words(picture, *b, whole)
			<-free
		})
	}
	working.Wait()
	return errors.Join(errs...)
}

// words gives the text in the box: only of its head or, if whole, all of it with a closer look at a number. A "?" stands for
// a digit that is not clear and for what the edge of the picture cuts off: an amount without it would look as good as the
// right one.
func (s Script) words(p *image.Gray, b box, whole bool) (string, error) {
	if !whole {
		b = b.head()
	}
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
	n, digits := utf8.RuneCountInString(strings.ReplaceAll(text, " ", "")), len(digit().FindAllString(text, -1))
	if usual := 25 * float64(n); whole && digits > 2 && digits > n/4 && (usual < .85*w || usual > w/.85) {
		again, err := s.letters(p, b, min(max(usual, w/2), 2*w))
		if err != nil {
			return "", err
		}
		if len(digit().FindAllString(again, -1)) >= digits {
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
	out, err := s.Read(b.cut(p, h, wide, .5, .5), h, wide)
	if err != nil {
		return "", err
	}
	classes := len(s.Letters) + 2 // the blank, the letters and the space
	if len(out)%classes != 0 {
		return "", fmt.Errorf("%d numbers do not fit %d letters", len(out), len(s.Letters))
	}

	type run struct { // steps one after another that saw the same
		class, first int
		sure         float32
	}
	var runs []run
	for step := 0; len(out) > 0; step++ {
		best := 0
		for i, p := range out[:classes] {
			if p > out[best] {
				best = i
			}
		}
		if len(runs) == 0 || runs[len(runs)-1].class != best {
			runs = append(runs, run{class: best, first: step})
		}
		last := &runs[len(runs)-1]
		last.sure = max(last.sure, out[best])
		out = out[classes:]
	}

	var text strings.Builder
	lastDigit := -1 // where it began, if the last letter is one
	for _, r := range runs {
		if r.class == 0 {
			continue
		}
		if lastDigit >= 0 && r.first-lastDigit > 4 { // room for one more: a digit that is not printed or not seen
			text.WriteByte(' ')
		}
		lastDigit = -1
		letter := " "
		if r.class < classes-1 {
			letter = s.Letters[r.class-1]
		}
		if strings.Contains("0123456789", letter) {
			lastDigit = r.first
			if r.sure < .7 {
				letter = "?"
			}
		}
		text.WriteString(letter)
	}
	return strings.TrimSpace(text.String()), nil
}
