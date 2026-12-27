package ui

import (
	"image"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// TestQRCode: a family code comes out module for module as another program draws it: segno 1.6.6, version 3-M, mask 0.
func TestQRCode(t *testing.T) {
	const want = `
#######...#####.#.###.#######
#.....#.##..#.#..####.#.....#
#.###.#...##..####..#.#.###.#
#.###.#..###...####.#.#.###.#
#.###.#.#..#####......#.###.#
#.....#..##.###..#....#.....#
#######.#.#.#.#.#.#.#.#######
.........#####..#...#........
#.#.#.#..######....#....#..#.
..#..#..##.####..###.###.##.#
..#.####....#.#.###.#...#.###
.####..#....##..#####.#.#####
#.#.###.#.#.#.#.#..##.#..###.
.###.......#.....#.#.###..#..
##....#.#..#.#....#..###...#.
.#.#...#.........###.#..###.#
.##..##.##.....#..#.##.#..###
....#...#..#.#.#.##.####.###.
#.#####.#####.#.....##...#..#
.#.#.#.#.....###.#.####.#..#.
#...###....#..###########..##
........##....#..#.##...#.#..
#######....###.#...##.#.#...#
#.....#..##....#..###...##.#.
#.###.#.##..#..###..########.
#.###.#...#.#..#....#.#..##..
#.###.#.#..##..##......#..#.#
#.....#..#.##.####.#.......##
#######.#.#.##.##......####.#
`
	img := qrCode("75MHAWLWJN4EV4PPFVVVLARII2HBHAWIDK2FSOEEXVDRDXCQDQJYCSVJ")
	var got strings.Builder
	for y := range qrSide {
		got.WriteByte('\n')
		for x := range qrSide {
			got.WriteByte(map[uint8]byte{0: '#', 0xFF: '.'}[img.GrayAt(x, y).Y])
		}
	}
	got.WriteByte('\n')
	if got.String() != want {
		t.Errorf("got%s\nwant%s", got.String(), want)
	}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if !image.Pt(x, y).In(image.Rect(0, 0, qrSide, qrSide)) && img.GrayAt(x, y).Y != 0xFF {
				t.Fatalf("the margin a reader needs is dark at %d, %d", x, y)
			}
		}
	}
}

// TestQRSideways: on a phone lying on its side the QR code shrinks, and the hint and the button stay clear of it.
func TestQRSideways(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.w.Resize(fyne.NewSize(800, 360))
	d.u.showQR(family)
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	qr := find(d.screen(), func(i *canvas.Image) bool { return i.Image != nil })
	hint := find(d.screen(), func(l *widget.Label) bool { return strings.HasPrefix(l.Text, "На новом телефоне") })
	closing := find(d.screen(), func(b *widget.Button) bool { return b.Text == "Закрыть" })
	if qrEnd, hintEnd := at(qr).Y+qr.Size().Height, at(hint).Y+hint.Size().Height; qrEnd > at(hint).Y || hintEnd > at(closing).Y {
		t.Errorf("QR code to %v, hint %v to %v, button from %v", qrEnd, at(hint).Y, hintEnd, at(closing).Y)
	}
}
