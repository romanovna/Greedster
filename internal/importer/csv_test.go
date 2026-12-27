package importer

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

// utf16le encodes s as Excel's "Unicode Text": UTF-16 little-endian with a BOM.
func utf16le(s string) []byte {
	out := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// JSON turns bytes that are not UTF-8 into U+FFFD, so two devices would hold different values for one cell for ever
// . The file is refused before its columns are looked up: in Windows-1251 not even their names are UTF-8.
func TestParseCSVNotUTF8(t *testing.T) {
	const want = "файл не в UTF-8: сохраните его как «CSV UTF-8»"
	latin1 := []byte("Date,Type,Category,Amount,Currency,Note\n2026-12-01,Expense,Groceries,1234.50,RUB,caf\xe9\n")
	cp1251 := []byte{
		0xC4, 0xE0, 0xF2, 0xE0, ';', 0xD2, 0xE8, 0xEF, ';', 0xCA, 0xE0, 0xF2, 0xE5, 0xE3, 0xEE, 0xF0, 0xE8, 0xFF,
		';', 0xD1, 0xF3, 0xEC, 0xEC, 0xE0, ';', 0xC2, 0xE0, 0xEB, 0xFE, 0xF2, 0xE0, '\n',
	}
	utf16File := utf16le("Дата;Тип;Категория;Сумма;Валюта\n01.12.2026;Расход;Продукты;100;RUB\n")
	for name, data := range map[string][]byte{"Latin-1": latin1, "Windows-1251": cp1251, "UTF-16": utf16File} {
		got, err := ParseCSV(strings.NewReader(string(data)), "Мама", testWords)
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %q", name, err, want)
		}
		if len(got) != 0 {
			t.Errorf("%s: got %d entries, want none", name, len(got))
		}
	}
}
