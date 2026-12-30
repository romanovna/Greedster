package receipt

import (
	"errors"
	"image"
	"math"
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

func shade(letter int) uint8 { return uint8(5 + 9*letter) }

// word is some text on a picture, its middle left at x, y and its line turned by angle degrees. "_" is a hole in it.
type word struct {
	x, y, angle float64
	text        string
}

func draw(words ...word) *image.Gray {
	const letter, gap, height = 20, 10, 20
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
			if at := slices.Index([]rune(alphabet), text[int(u)/(letter+gap)]); at >= 0 && int(u)%(letter+gap) < letter {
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
		{"cut off", []word{{-70, 300, 0, "ИТОГ"}, {550, 300, 0, "=1500.00"}}, []string{"?ОГ =1500.?"}},
		{"an empty picture", nil, []string{}},
	} {
		r := Reader{Find: findBars, Scripts: []Script{{Read: readShades, Letters: letters}}}
		if got, err := r.Lines(draw(c.words...)); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}

func TestLinesInTurn(t *testing.T) {
	letters := strings.Split(strings.TrimSuffix(alphabet, " "), "")
	other := slices.Clone(letters)
	other[0] = "И́"
	p := draw(word{60, 300, 0, "ИТОГ"})
	r := Reader{Find: findBars, Scripts: []Script{{readShades, letters}, {readShades, other}}}
	for i, want := range []string{"ИТОГ", "И́ТОГ", "ИТОГ"} {
		if got, err := r.Lines(p); err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("picture %d: got %q, %v, want %q", i, got, err, want)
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
		"finding":                {Reader{Find: fail, Scripts: []Script{{readShades, letters}}}, broken},
		"reading":                {Reader{Find: findBars, Scripts: []Script{{fail, letters}}}, broken},
		"letters of another one": {Reader{Find: findBars, Scripts: []Script{{readShades, letters[1:]}}}, nil},
	} {
		if got, err := c.reader.Lines(p); err == nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
}
