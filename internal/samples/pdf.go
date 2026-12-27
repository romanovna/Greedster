// Package samples makes up bank statements and CSV files in the layouts Greedster imports. Tests build their
// fixtures from it and `task samples` writes them out for trying imports by hand, so both change together.
// The app never imports it. All names, accounts and sums are made up; never copy them from a real statement.
package samples

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// Text is a string printed at a point of a page, as a bank's report engine places table cells.
type Text struct {
	X, Y float64
	S    string
}

// PDF lays out pages of text in Helvetica for ASCII, else in a font that maps two-byte codes to Unicode's
// Basic Multilingual Plane, as banks embed.
func PDF(pages ...[]Text) []byte {
	esc := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	var ranges []string
	for hi := range 0x100 {
		if hi < 0xD8 || hi > 0xDF { // surrogate halves map to nothing
			ranges = append(ranges, fmt.Sprintf("<%02X00> <%02XFF> <%02X00>", hi, hi, hi))
		}
	}
	var cmap strings.Builder
	cmap.WriteString("/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /Fake-UCS def /CMapType 2 def\n" +
		"1 begincodespacerange <0000> <FFFF> endcodespacerange\n")
	for c := range slices.Chunk(ranges, 100) { // a block holds at most 100 ranges
		fmt.Fprintf(&cmap, "%d beginbfrange\n%s\nendbfrange\n", len(c), strings.Join(c, "\n"))
	}
	cmap.WriteString("endcmap CMapName currentdict /CMap defineresource pop end end\n")
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		"<< /Type /Font /Subtype /Type0 /BaseFont /Fake /Encoding /Identity-H /DescendantFonts [5 0 R] /ToUnicode 6 0 R >>",
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /Fake /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /DW 500 >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", cmap.Len(), cmap.String())}
	var kids []string
	for _, page := range pages {
		var content strings.Builder
		for _, t := range page {
			text := "(" + esc.Replace(t.S) + ")"
			font := "F1"
			if strings.ContainsFunc(t.S, func(r rune) bool { return r > 0x7e }) {
				var hex strings.Builder
				for _, u := range utf16.Encode([]rune(t.S)) {
					fmt.Fprintf(&hex, "%04X", u)
				}
				text, font = "<"+hex.String()+">", "F2"
			}
			fmt.Fprintf(&content, "BT /%s 9 Tf 1 0 0 1 %g %g Tm %s Tj ET\n", font, t.X, t.Y, text)
		}
		kids = append(kids, fmt.Sprintf("%d 0 R", len(objs)+1))
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", len(objs)+2),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages))
	return Objects(objs...)
}

// Objects is a PDF file of objs, numbered from 1, the first its catalog.
func Objects(objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R /ID [<00112233445566778899aabbccddeeff> <00112233445566778899aabbccddeeff>] >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

// Retext replaces every text old on pages with to and returns how many it replaced. It misprints a statement on purpose.
func Retext(pages [][]Text, old, to string) int {
	n := 0
	for _, page := range pages {
		for i := range page {
			if page[i].S == old {
				page[i].S = to
				n++
			}
		}
	}
	return n
}

// amount prints minor units without a sign, thousands split by thou.
func amount(v int64, thou, dec string) string {
	if v < 0 {
		v = -v
	}
	s := strconv.FormatInt(v/100, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + thou + s[i:]
	}
	return fmt.Sprintf("%s%s%02d", s, dec, v%100)
}

func en(v int64) string { return amount(v, ",", ".") }

// rx is where s starts so that it ends near edge, as banks right-align figures.
func rx(edge float64, s string) float64 { return edge - 4.6*float64(utf8.RuneCountInString(s)) }

// day prints an ISO date in a bank's layout.
func day(iso, layout string) string {
	d, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		panic(fmt.Sprintf("samples: date %q: %v", iso, err))
	}
	return d.Format(layout)
}
