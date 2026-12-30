package receipt

import (
	"errors"
	"image"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The made-up networks see a line of text as a light bar with a dark square for each letter, its shade telling which one.
const (
	alphabet = "ИТОГЧЕКНДС=.0123456789 "
	paper    = 255
	bar      = 230
)

var none = regexp.MustCompile("$^.")

func shade(letter int) uint8 { return uint8(5 + 9*letter) }

// word is some text on a picture, its middle left at x, y and its line turned by angle degrees. "_" is a hole in it.
type word struct {
	x, y, angle float64
	text        string
}

func draw(words ...word) *image.Gray {
	const letter, gap, height = 20, 10, 28
	p := image.NewGray(image.Rect(0, 0, 720, 1280))
	for i := range p.Pix {
		p.Pix[i] = paper
		for _, w := range words {
			sin, cos := math.Sincos(w.angle * math.Pi / 180)
			dx, dy := float64(i%p.Stride)-w.x, float64(i/p.Stride)-w.y
			u, v := dx*cos+dy*sin, dy*cos-dx*sin
			text := []rune(w.text)
			if u < 0 || u >= float64(len(text)*(letter+gap)) || math.Abs(v) > height/2 {
				continue
			}
			p.Pix[i] = bar
			if at := slices.Index([]rune(alphabet), text[int(u)/(letter+gap)]); at >= 0 && int(u)%(letter+gap) < letter && math.Abs(v) < height/2-3 {
				p.Pix[i] = shade(at)
			}
		}
	}
	return p
}

func findBars(in []float32, h, w int) ([]float32, []int, error) {
	out := make([]float32, h*w)
	for i := range out {
		if in[i] != in[i+h*w] || in[i] != in[i+2*h*w] {
			return nil, nil, errors.New("the planes differ")
		}
		if v := (in[i]*.226 + .449) * 255; v < (paper+bar)/2 {
			out[i] = .9
		}
	}
	return out, []int{1, 1, h, w}, nil
}

// readShades gives one step for every 8 pixels, as the real network does. It is less sure of an 8 than of the rest.
func readShades(in []float32, h, w int) ([]float32, []int, error) {
	classes := len([]rune(alphabet)) + 1
	steps := w / 8
	out := make([]float32, steps*classes)
	row := in[h/2*w:]
	for s := range steps {
		saw := 0
		for i := range []rune(alphabet) {
			same := true
			for x := s*8 + 2; x < s*8+6; x++ {
				same = same && math.Abs(float64((row[x]*.5+.5)*255)-float64(shade(i))) < 2
			}
			if same {
				saw = i + 1
			}
		}
		out[s*classes+saw] = 1
		if saw > 0 && []rune(alphabet)[saw-1] == '8' {
			out[s*classes+saw] = .6
		}
	}
	return out, []int{1, steps, classes}, nil
}

func TestLines(t *testing.T) {
	letters := strings.Split(strings.TrimSuffix(alphabet, " "), "")
	for _, c := range []struct {
		name  string
		words []word
		want  []string
	}{
		{"straight", []word{{60, 900, 0, "НДС"}, {60, 840, 0, "ИТОГ"}, {400, 840, 0, "=1500.00"}, {200, 100, 0, "ЧЕК 0012"}, {430, 900, 0, "=250.00"}},
			[]string{"ЧЕК 0012", "ИТОГ =1500.00", "НДС =250.00"}},
		{"tilted to the right", []word{{200, 200, 12, "ЧЕК 0012"}, {100, 500, 12, "ИТОГ"}, {393, 562, 12, "=1500.00"}, {88, 559, 12, "НДС"}, {381, 621, 12, "=250.00"}},
			[]string{"ЧЕК 0012", "ИТОГ =1500.00", "НДС =250.00"}},
		{"tilted to the left", []word{{100, 300, -20, "ЧЕК 0012"}, {100, 600, -20, "ИТОГ"}, {382, 497, -20, "=1500.00"}, {121, 656, -20, "НДС"}, {403, 553, -20, "=250.00"}},
			[]string{"ЧЕК 0012", "ИТОГ =1500.00", "НДС =250.00"}},
		{"curled: the left goes up, the right down", []word{{60, 600, -8, "ИТОГ"}, {420, 580, 5, "=1500.00"}, {60, 635, -8, "НДС"}, {420, 615, 5, "=250.00"}},
			[]string{"ИТОГ =1500.00", "НДС =250.00"}},
		{"not clear", []word{{60, 300, 0, "ИТОГ"}, {400, 300, 0, "=1800.00"}}, []string{"ИТОГ =1?00.00"}},
		{"not printed", []word{{60, 300, 0, "ИТОГ"}, {400, 300, 0, "=15_0.00"}}, []string{"ИТОГ =15 0.00"}},
		{"the paper's own print along its edge", []word{{650, 200, 90, "НДСЧЕК"}, {60, 400, 0, "ИТОГ"}, {350, 400, 0, "=1500.00"}}, []string{"ИТОГ =1500.00"}},
		{"a number in two pieces", []word{{60, 400, 0, "ИТОГ"}, {350, 400, 0, "=15"}, {455, 400, 0, "00.00"}}, []string{"ИТОГ =1500.00"}},
		{"cut off", []word{{-70, 300, 0, "ЧЕК 0012"}, {60, 400, 0, "ИТОГ"}, {550, 400, 0, "=1500.00"}}, []string{"?К 0012", "ИТОГ =1500.?"}},
		{"lines that touch", []word{{60, 100, 0, "ЧЕК 0012"}, {60, 160, 0, "НДС"}, {400, 160, 0, "=37.45"}, {60, 220, 0, "ЧЕК"}, {60, 300, 0, "НДС"}, {400, 300, 0, "=250.00"}, {60, 328, 0, "ИТОГ"}, {400, 328, 0, "=1500.00"}},
			[]string{"ЧЕК 0012", "НДС =37.45", "ЧЕК", "НДС =250.00", "ИТОГ =1500.00"}},
		{"an empty picture", nil, []string{}},
	} {
		r := Reader{Find: findBars, Scripts: []Script{{readShades, letters, none}}}
		if got, err := r.Lines(draw(c.words...)); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}

// TestLinesInAHurry: amounts are read only once a word names the total, and of the picture after that only the part around it.
func TestLinesInAHurry(t *testing.T) {
	letters := strings.Split(strings.TrimSuffix(alphabet, " "), "")
	goods := []word{{60, 200, 0, "ЧЕК"}, {400, 200, 0, "=250.00"}}
	whole := append([]word{{60, 700, 0, "ИТОГ"}, {400, 700, 0, "=1500.00"}, {60, 1100, 0, "НДС"}, {400, 1100, 0, "=250.00"}}, goods...)
	middle := []word{{60, 200, 0, "12"}, {250, 200, 0, "ЧЕК"}, {500, 200, 0, "=250.00"}, {60, 700, 0, "ЧЕК"}, {230, 700, 0, "ИТОГ"}, {420, 700, 0, "=1500.00"}}
	r := Reader{Find: findBars, Scripts: []Script{{readShades, letters, none}}}
	for i, c := range []struct {
		words []word
		want  []string
	}{
		{goods, []string{"ЧЕК"}},
		{whole, []string{"ЧЕК =250.00", "ИТОГ =1500.00", "НДС =250.00"}},
		{whole, []string{"ИТОГ =1500.00"}},
		{whole, []string{"ЧЕК =250.00", "ИТОГ =1500.00", "НДС =250.00"}},
		{goods, []string{}},
		{goods, []string{"ЧЕК"}},
		{whole, []string{"ЧЕК =250.00", "ИТОГ =1500.00", "НДС =250.00"}},
		{[]word{{60, 200, 0, "ЧЕК"}, {60, 770, 0, "ИТОГ"}, {400, 770, 0, "=1500.00"}}, []string{"ИТОГ =1500.00"}}, // the hand has moved
		{middle, []string{"12", "ЧЕК ИТОГ =1500.00"}},
	} {
		if got, err := r.Lines(draw(c.words...)); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("picture %d: got %q, %v, want %q", i, got, err, c.want)
		}
	}
}

// TestLinesInTurn: pictures are read in one script after another until one finds words of its own.
func TestLinesInTurn(t *testing.T) {
	letters := strings.Split(strings.TrimSuffix(alphabet, " "), "")
	other := slices.Clone(letters)
	other[0] = "И́"
	first, second := Script{readShades, letters, regexp.MustCompile("ЧЕК")}, Script{readShades, other, regexp.MustCompile("И́ТОГ")}
	r := Reader{Find: findBars, Scripts: []Script{first, second}}
	for i, c := range [][2]string{{"ЧЕК И", "ЧЕК И"}, {"ЧЕК И", "ЧЕК И"}, {"И 100", "И 100"}, {"И 100", "И́ 100"}, {"И 100", "И 100"}, {"ИТОГ", "И́ТОГ"}, {"ИТОГ", "И́ТОГ"}} {
		if got, err := r.Lines(draw(word{60, 300, 0, c[0]})); err != nil || !slices.Equal(got, c[1:]) {
			t.Errorf("picture %d: got %q, %v, want %q", i, got, err, c[1:])
		}
	}
}

func TestLinesFail(t *testing.T) {
	letters := strings.Split(strings.TrimSuffix(alphabet, " "), "")
	broken := errors.New("out of memory")
	fail := func([]float32, int, int) ([]float32, []int, error) { return nil, nil, broken }
	p := draw(word{60, 300, 0, "ИТОГ"})
	for name, c := range map[string]struct {
		reader Reader
		want   error // nil for any
	}{
		"finding":                {Reader{Find: fail, Scripts: []Script{{readShades, letters, none}}}, broken},
		"reading":                {Reader{Find: findBars, Scripts: []Script{{fail, letters, none}}}, broken},
		"letters of another one": {Reader{Find: findBars, Scripts: []Script{{readShades, letters[1:], none}}}, nil},
	} {
		if got, err := c.reader.Lines(p); err == nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
}
