package receipt

import (
	"errors"
	"fmt"
	"image"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

// Network runs a neural network on a picture of 3 colour planes, each h by w.
type Network func(input []float32, h, w int) (output []float32, err error)

// Script reads lines printed in one alphabet, and in Latin letters and digits.
type Script struct {
	Read    Network
	Letters []string       // what each class of the output after the first, blank one stands for
	Own     *regexp.Regexp // words no other script has
}

var digit = lazy(`[\d?]`)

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
		x, y := b.at(end, 0)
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
