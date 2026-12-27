package ui

import (
	_ "embed"
	"image/color"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

const (
	// colorNameSurface fills cards and panels; it sits one step above the window background.
	colorNameSurface fyne.ThemeColorName = "surface"
	// colorNameIncome and colorNameExpense colour money: the hamster icon's coin gold and nose pink,
	// which colour-blind readers tell apart, unlike green and red. Success and Error stay for states.
	colorNameIncome  fyne.ThemeColorName = "income"
	colorNameExpense fyne.ThemeColorName = "expense"
	// colorNameHeroTop and colorNameHeroBottom are the header's blue, dark enough for white text.
	colorNameHeroTop    fyne.ThemeColorName = "heroTop"
	colorNameHeroBottom fyne.ThemeColorName = "heroBottom"
	// colorNameIncomeMark and colorNameExpenseMark fill chart marks: brighter than the text colours, validated as a
	// pair for colour-blind readers on both surfaces. colorNameMuted is the grey of context and "the rest".
	colorNameIncomeMark  fyne.ThemeColorName = "incomeMark"
	colorNameExpenseMark fyne.ThemeColorName = "expenseMark"
	colorNameMuted       fyne.ThemeColorName = "muted"
	// colorNameBand fills the corridor of usual months behind the pace line: muted at about a third over the surface,
	// opaque so its day-wide slices overlap without seams.
	colorNameBand fyne.ThemeColorName = "band"
	// colorNameHeatInk is text on the darkest heat step: white on light, near black on dark, where it is brightest.
	colorNameHeatInk fyne.ThemeColorName = "heatInk"
	// colorNameAccent marks the page shown in the dock: primary is too pale there for a caption.
	colorNameAccent fyne.ThemeColorName = "accent"
	// colorNameGlass tints the dock's blur; colorNameGlassEdge outlines it.
	colorNameGlass     fyne.ThemeColorName = "glass"
	colorNameGlassEdge fyne.ThemeColorName = "glassEdge"
)

// heatColors shade a heat table's cells from little to much: one pink hue, darker for more on light, brighter on dark.
var heatColors = [...]fyne.ThemeColorName{"heat0", "heat1", "heat2", "heat3", "heat4"}

// categoryColors tell categories apart: six hues that stay distinct for colour-blind readers. None is gold, which
// is income's: a spending category in it read as income.
var categoryColors = [...]fyne.ThemeColorName{"category0", "category1", "category2", "category3", "category4", "category5"}

// categoryInks are the categoryColors for an icon on its tint: darker on light, lighter on dark, contrast ≥ 4.5.
var categoryInks = [...]fyne.ThemeColorName{"categoryInk0", "categoryInk1", "categoryInk2", "categoryInk3", "categoryInk4", "categoryInk5"}

// ink is the colour of an icon or a letter on c's tint; income's gold and the grey of "Прочее" are dark enough as is.
func ink(c fyne.ThemeColorName) fyne.ThemeColorName {
	if i := slices.Index(categoryColors[:], c); i >= 0 {
		return categoryInks[i]
	}
	return c
}

// Theme is the hamster icon's palette: its blue for accents, gold for income, pink for spending, set in Nunito.
type Theme struct{}

// themeChoice is the theme this device's settings ask for, "light" or "dark"; anything else is the system's.
var themeChoice string

// PaintBars colours the clock over the app and the buttons under it for a themeChoice each. Only cmd/greedster on
// Android needs it: they go by the system's theme there, so on the other one of ours they would not show.
var PaintBars = func(clock, buttons string) {}

// readTheme takes the theme from the device's settings and repaints the app if it is another one.
func readTheme(home *ledger.Home) {
	was := themeChoice
	themeChoice, _ = home.Get("theme") // on error the system's, the default
	if themeChoice == was {
		return
	}
	s := fyne.CurrentApp().Settings()
	s.SetTheme(s.Theme())
}

// palette holds {light, dark} pairs; names not listed fall back to the default theme.
var palette = map[fyne.ThemeColorName][2]color.Color{
	// No channel over 0xfd: Fyne's phone driver scales it past 1, and some phones paint yellow then.
	theme.ColorNameBackground:          {rgb(0xf3f5fd), rgb(0x0d1130)},
	colorNameSurface:                   {rgb(0xffffff), rgb(0x1a1f45)},
	theme.ColorNameOverlayBackground:   {rgb(0xffffff), rgb(0x1a1f45)},
	theme.ColorNameMenuBackground:      {rgb(0xffffff), rgb(0x232a5a)},
	theme.ColorNameHeaderBackground:    {rgb(0xf3f5ff), rgb(0x11163a)},
	theme.ColorNameForeground:          {rgb(0x1d2129), rgb(0xeef1ff)},
	theme.ColorNamePlaceHolder:         {rgb(0x6e7682), rgb(0xa3abd6)},
	theme.ColorNameDisabled:            {rgb(0xa8afb9), rgb(0x4e5584)},
	theme.ColorNamePrimary:             {rgb(0x4c6ef5), rgb(0x5c7cfa)},
	theme.ColorNameHyperlink:           {rgb(0x4c6ef5), rgb(0x91a7ff)},
	theme.ColorNameForegroundOnPrimary: {rgb(0xffffff), rgb(0xffffff)},
	theme.ColorNameFocus:               {rgba(0x4c6ef5, 0x33), rgba(0x91a7ff, 0x40)},
	theme.ColorNameSelection:           {rgba(0x4c6ef5, 0x33), rgba(0x91a7ff, 0x40)},
	theme.ColorNameSuccess:             {rgb(0x2f9e44), rgb(0x51cf66)},
	theme.ColorNameError:               {rgb(0xe03131), rgb(0xff6b6b)},
	theme.ColorNameWarning:             {rgb(0xd9480f), rgb(0xffa94d)},
	colorNameIncome:                    {rgb(0x9c5d00), rgb(0xfcc419)}, // text contrast ≥ 4.5 on both backgrounds
	colorNameExpense:                   {rgb(0xc2255c), rgb(0xf783ac)},
	theme.ColorNameButton:              {rgb(0xe8ebfa), rgb(0x262c5e)},
	theme.ColorNameDisabledButton:      {rgb(0xeef0f7), rgb(0x1e2350)},
	theme.ColorNameInputBackground:     {rgb(0xf0f2fb), rgb(0x222858)},
	theme.ColorNameInputBorder:         {rgb(0xc3cadf), rgb(0x4a5290)},
	theme.ColorNameSeparator:           {rgb(0xe6e9f5), rgb(0x2a3066)},
	theme.ColorNameHover:               {rgba(0x000000, 0x0b), rgba(0xffffff, 0x0f)},
	colorNameHeroTop:                   {rgb(0x3b5bdb), rgb(0x2b3a99)},
	colorNameHeroBottom:                {rgb(0x364fc7), rgb(0x1f2a6b)},
	colorNameIncomeMark:                {rgb(0xf2a600), rgb(0xd28e05)},
	colorNameExpenseMark:               {rgb(0xee7fac), rgb(0xe24d8b)},
	colorNameMuted:                     {rgb(0xb4bac6), rgb(0x5d6496)},
	colorNameBand:                      {rgb(0xe3e5e9), rgb(0x343964)},
	heatColors[0]:                      {rgb(0xffdeeb), rgb(0x40275a)},
	heatColors[1]:                      {rgb(0xfcc2d7), rgb(0x6e2f6b)},
	heatColors[2]:                      {rgb(0xf783ac), rgb(0xa3367a)},
	heatColors[3]:                      {rgb(0xe64980), rgb(0xd9488a)},
	heatColors[4]:                      {rgb(0xc2255c), rgb(0xf783ac)},
	colorNameHeatInk:                   {rgb(0xffffff), rgb(0x1d2129)},
	colorNameAccent:                    {rgb(0x3b5bdb), rgb(0x91a7ff)},
	colorNameGlass:                     {rgba(0xffffff, 0xb8), rgba(0x232a5a, 0xc8)},
	colorNameGlassEdge:                 {rgba(0x4c6ef5, 0x40), rgba(0xffffff, 0x24)},
	categoryColors[0]:                  {rgb(0x257de0), rgb(0x338ced)}, // blue
	categoryColors[1]:                  {rgb(0xf47230), rgb(0xe76624)}, // orange
	categoryColors[2]:                  {rgb(0x00b894), rgb(0x00a888)}, // teal
	categoryColors[3]:                  {rgb(0xee7fac), rgb(0xe24d8b)}, // pink
	categoryColors[4]:                  {rgb(0x008a17), rgb(0x0aac23)}, // green
	categoryColors[5]:                  {rgb(0x6a4ce2), rgb(0x9887ef)}, // violet
	categoryInks[0]:                    {rgb(0x1c5fb0), rgb(0x99c6f6)},
	categoryInks[1]:                    {rgb(0xb0420c), rgb(0xf3b292)},
	categoryInks[2]:                    {rgb(0x00735c), rgb(0x80d4c4)},
	categoryInks[3]:                    {rgb(0xb03a6e), rgb(0xf0a6c5)},
	categoryInks[4]:                    {rgb(0x00690f), rgb(0x84d691)},
	categoryInks[5]:                    {rgb(0x5538c8), rgb(0xccc3f7)},
}

func (Theme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch themeChoice {
	case "light":
		v = theme.VariantLight
	case "dark":
		v = theme.VariantDark
	}
	if c, ok := palette[n]; ok {
		if v == theme.VariantDark {
			return c[1]
		}
		return c[0]
	}
	return theme.DefaultTheme().Color(n, v)
}

func (Theme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameInputRadius, theme.SizeNameButtonRadius:
		return 12
	case theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNameCardRadius, theme.SizeNameDialogRadius:
		return 22
	}
	return theme.DefaultTheme().Size(n)
}

// Nunito is static instances of the OFL variable font (fonts/OFL.txt): its default instance is ExtraLight,
// and Fyne cannot pick a weight. Its digits are all one width, so amounts line up in columns.
var (
	//go:embed fonts/Nunito-Medium.ttf
	nunitoRegular []byte
	//go:embed fonts/Nunito-ExtraBold.ttf
	nunitoBold []byte

	fontRegular = fyne.NewStaticResource("Nunito-Medium.ttf", nunitoRegular)
	fontBold    = fyne.NewStaticResource("Nunito-ExtraBold.ttf", nunitoBold)
)

func (Theme) Font(s fyne.TextStyle) fyne.Resource {
	switch {
	case s.Monospace || s.Symbol:
		return theme.DefaultTheme().Font(s)
	case s.Bold:
		return fontBold
	}
	return fontRegular
}

func (Theme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }

// heroTheme is Theme on the blue header: white text and icons, money in pale gold and pink, a bigger balance.
type heroTheme struct{ Theme }

func (t heroTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameForeground:
		return rgb(0xffffff)
	case theme.ColorNamePlaceHolder:
		return rgb(0xe5eaff) // contrast ≥ 4.5 on both blues, like the colours below
	case colorNameIncome:
		return rgb(0xffec99)
	case colorNameExpense:
		return rgb(0xffdeeb)
	case theme.ColorNameHover:
		return rgba(0xffffff, 0x1f)
	case theme.ColorNamePressed:
		return rgba(0xffffff, 0x33)
	}
	return t.Theme.Color(n, v)
}

func (t heroTheme) Size(n fyne.ThemeSizeName) float32 {
	if n == theme.SizeNameHeadingText {
		return 30
	}
	return t.Theme.Size(n)
}

// barless is Theme without scroll bars, for the shelf on a phone: a finger needs none, and the tile cut at the edge
// says there is more.
type barless struct{ Theme }

// Color hides what a bar of no height still leaves on a phone: Fyne softens its edges into a hairline.
func (t barless) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if n == theme.ColorNameScrollBar {
		return color.Transparent
	}
	return t.Theme.Color(n, v)
}

// Size leaves the bar no room, so that no finger drags it either.
func (t barless) Size(n fyne.ThemeSizeName) float32 {
	if n == theme.SizeNameScrollBar || n == theme.SizeNameScrollBarSmall {
		return 0
	}
	return t.Theme.Size(n)
}

// themeColor is looked up when painted, so a canvas.Rectangle filled with it follows light/dark switches
// (a plain color would stay as it was when the rectangle was created). Not for a canvas.Text: see colorText.
type themeColor fyne.ThemeColorName

func (c themeColor) RGBA() (r, g, b, a uint32) {
	return theme.Color(fyne.ThemeColorName(c)).RGBA()
}

// faded is a theme color at a third of its opacity, looked up when painted like themeColor.
type faded fyne.ThemeColorName

func (c faded) RGBA() (r, g, b, a uint32) { return part(fyne.ThemeColorName(c), 3) }

// tinted is a theme color at a fifth of its opacity: the ground under a category's icon.
type tinted fyne.ThemeColorName

func (c tinted) RGBA() (r, g, b, a uint32) { return part(fyne.ThemeColorName(c), 5) }

func part(c fyne.ThemeColorName, of uint32) (r, g, b, a uint32) {
	r, g, b, a = theme.Color(c).RGBA()
	return r / of, g / of, b / of, a / of // premultiplied, so scaling all four keeps the hue
}

// colorText is a canvas.Text in a theme colour. Fyne reuses a text's drawing while its Color stays the same value, and
// a themeColor does in both themes, so each Refresh, which a light/dark switch calls, looks the colour up anew.
type colorText struct {
	widget.BaseWidget
	Text      string
	TextSize  float32
	TextStyle fyne.TextStyle
	Alignment fyne.TextAlign
	Color     fyne.ThemeColorName
	drawn     canvas.Text
}

func newColorText(text string, c fyne.ThemeColorName) *colorText {
	t := &colorText{Text: text, TextSize: theme.TextSize(), Color: c}
	t.ExtendBaseWidget(t)
	return t
}

func (t *colorText) CreateRenderer() fyne.WidgetRenderer {
	t.draw()
	return widget.NewSimpleRenderer(&t.drawn)
}

func (t *colorText) Refresh() {
	t.draw()
	t.BaseWidget.Refresh()
}

func (t *colorText) draw() {
	d := &t.drawn
	d.Text, d.TextSize, d.TextStyle, d.Alignment, d.Color = t.Text, t.TextSize, t.TextStyle, t.Alignment, theme.Color(t.Color)
}

func rgb(hex uint32) color.NRGBA { return rgba(hex, 0xff) }

func rgba(hex uint32, a uint8) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: a}
}
