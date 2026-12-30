package ui

import (
	"cmp"
	"embed"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"

	"greedster/internal/ledger"
)

// iconFiles are Phosphor Icons in the fill weight (icons/LICENSE, MIT): filled shapes, as Fyne does not scale strokes.
//
//go:embed icons/*.svg
var iconFiles embed.FS

// categoryIcons names each preset's drawing.
var categoryIcons = map[string]string{
	"Продукты": "basket", "Кафе и рестораны": "fork-knife", "Доставка еды": "hamburger",
	"Жильё": "house", "Коммуналка": "lightbulb", "Связь": "device-mobile", "Подписки": "monitor-play", "Дом и быт": "armchair",
	"Уборка и стирка": "broom", "Техника": "devices", "Ремонт": "toolbox",
	"Транспорт": "bus", "Такси": "car-profile", "Заправка": "gas-pump", "Автосервис": "wrench", "Мотосервис": "motorcycle", "Путешествия": "airplane-tilt", "Визы и документы": "identification-card",
	"Здоровье": "pill", "Красота и уход": "scissors", "Спорт": "barbell", "Одежда": "t-shirt", "Развлечения": "game-controller", "Хобби": "puzzle-piece",
	"Кредиты": "credit-card", "Страховка": "umbrella", "Налоги": "bank", "Комиссии банка": "receipt",
	"Дети": "baby-carriage", "Образование": "graduation-cap", "Питомцы": "paw-print", "Подарки": "gift", "Помощь близким": "users-three", "Благотворительность": "hand-heart",
	"Зарплата": "wallet", "Премия": "trophy", "Фриланс": "laptop", "Проценты": "percent", "Инвестиции": "chart-line-up",
	"Сдача жилья": "key", "Кэшбэк": "coins", "Возвраты": "arrow-u-up-left", "Налоговый вычет": "calculator", "Пенсия и пособия": "hand-coins", "Продажа вещей": "tag",
	"Прочее": "dots-three-outline",
}

// ownIcons are the drawings to pick from for a category of the family's own, none of them a preset's. The names are
// stored and synced (Store.SetIcon): add new ones, never rename or drop one.
var ownIcons = []string{
	"coffee", "bread", "pizza", "ice-cream", "cake", "wine", "beer-bottle",
	"car", "taxi", "bicycle", "train", "sailboat", "tent",
	"fish", "cat", "dog", "tree", "plant", "flower",
	"soccer-ball", "swimming-pool", "music-notes", "ticket", "book-open", "camera", "palette",
	"hammer", "paint-roller", "washing-machine", "bed",
	"first-aid-kit", "tooth", "eyeglasses", "sneaker", "handbag",
	"storefront", "package", "briefcase", "piggy-bank", "heart", "star",
}

// categoryIcon is the category's drawing, to be coloured by the caller: a preset's, or the one the family chose for
// its own; nil for one that goes by its first letter.
func (u *ui) categoryIcon(category string) fyne.Resource {
	return drawing(cmp.Or(categoryIcons[category], u.icons[category]))
}

// drawing is the icon called name, nil if there is none: a newer version may have synced one this version lacks.
func drawing(name string) fyne.Resource {
	svg, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		return nil
	}
	return fyne.NewStaticResource(name+".svg", svg)
}

// iconPicker is a grid of icons for a category of the family's own, its letter first, in the category's colour, with
// the one it has outlined; a tap outlines another. chosen names the one outlined last.
func (u *ui) iconPicker(kind, category string) (grid *fyne.Container, chosen func() string) {
	icon := u.icons[category]
	hue := categoryColor(ledger.Entry{Kind: kind, Category: category})
	names := append([]string{""}, ownIcons...)
	outline := func() {
		for i, name := range names {
			bg := grid.Objects[i].(*tapArea).body.(*fyne.Container).Objects[0].(*fyne.Container).Objects[0].(*canvas.Rectangle)
			bg.StrokeWidth = 0
			if name == icon {
				bg.StrokeColor, bg.StrokeWidth = themeColor(theme.ColorNamePrimary), 3
			}
			bg.Refresh()
		}
	}
	grid = container.NewGridWithColumns(6)
	for _, name := range names {
		chip := newChip(chipSize)
		drawChip(chip, hue, drawing(name), category)
		grid.Add(newTapArea(chip, func() { icon = name; outline() }))
	}
	outline()
	return grid, func() string { return icon }
}
