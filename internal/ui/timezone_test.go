//go:build !race

package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
)

// Devices in different time zones need time.Local switched between their turns. It is process-wide, so
// the race detector flags http goroutines reading it meanwhile: harmless here, hence !race.

// TestE2EFamilyAcrossTimeZones: an entry keeps its day and month on every device, whatever their clocks say.
// UTC+14 and UTC−11 are 25 hours apart, so their calendars never show the same date, and at any moment
// at least one of them is on another date than UTC: a slip to UTC anywhere shows up.
func TestE2EFamilyAcrossTimeZones(t *testing.T) {
	test.NewTempApp(t)
	defer func(l *time.Location) { time.Local = l }(time.Local)
	east, west := time.FixedZone("UTC+14", 14*3600), time.FixedZone("UTC-11", -11*3600)

	time.Local = east // Papa's device; set again before each of his turns
	papa := install(t, "Папа", family, "Русский")
	papaToday := time.Now().Format(time.DateOnly)
	monthEnd := time.Now().AddDate(0, 0, -time.Now().Day()).Format(time.DateOnly)
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"}) // dated today by default
	papa.add(field{"Дата", monthEnd}, field{"Категория", "Транспорт"}, field{"Сумма", "300"})

	time.Local = west
	mama := install(t, "Мама", family, "Русский")
	mamaToday := time.Now().Format(time.DateOnly)
	exchange(mama, papa)
	mama.showMonth(papaToday[:7])
	mama.wantRow("Продукты", dayName(papaToday, mama.u.month.Year()), "Папа")
	mama.open("Продукты")
	mama.form(field{"Заметка", "кафе"}) // edited where it is a day earlier: the date must not move
	mama.showMonth(monthEnd[:7])
	mama.wantRow("Транспорт", dayName(monthEnd, mama.u.month.Year()))
	mama.showMonth(mamaToday[:7])
	mama.add(field{"Категория", "Дети"}, field{"Сумма", "700"})

	time.Local = east
	exchange(papa, mama)
	papa.showMonth(papaToday[:7])
	papa.wantRow("Продукты", dayName(papaToday, papa.u.month.Year()), "кафе")
	papa.showMonth(mamaToday[:7])
	papa.wantRow("Дети", dayName(mamaToday, papa.u.month.Year()), "Мама")
	papa.showMonth(monthEnd[:7])
	papa.wantRow("Транспорт", dayName(monthEnd, papa.u.month.Year()))
}
