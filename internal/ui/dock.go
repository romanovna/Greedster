package ui

import (
	"fmt"
	"image/color"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// navItem is a button of the dock: a page's icon over its caption, or the coin.
type navItem struct {
	widget.BaseWidget
	label   string
	res     fyne.Resource
	icon    *canvas.Image
	text    *colorText        // nil on the coin
	light   *canvas.Rectangle // on the icon: tinted while the page is shown, grey under the pointer, darker for a moment at a tap
	body    fyne.CanvasObject
	active  bool
	hovered bool
	onTap   func()
	onHold  func() // a long press or a right click, nil for the same as a tap
}

const pageIcon = 24

// newNavItem is the button of a page.
func newNavItem(label string, res fyne.Resource, onTap func()) *navItem {
	n := newDockIcon(label, res, fyne.NewSize(56, 28), onTap)
	n.text = newColorText(label, theme.ColorNamePlaceHolder)
	n.text.TextSize = theme.CaptionTextSize()
	n.text.Alignment = fyne.TextAlignCenter
	n.body = container.New(middle{}, container.NewVBox(container.NewCenter(container.NewStack(n.light, container.New(iconSize(pageIcon), n.icon))), n.text))
	return n
}

// coinSize is how wide the coin is, and how tall the pill of pages beside it.
const coinSize = 60

// newCoin is the button that adds an entry, or many from a file with a long press. It goes without a caption, so label
// names it for tests only.
func newCoin(label string, onTap, onHold func()) *navItem {
	n := newDockIcon(label, coinIcon, fyne.NewSquareSize(coinSize), onTap)
	n.body, n.onHold = container.NewStack(container.New(iconSize(coinSize), n.icon), n.light), onHold
	return n
}

// newUp is the round button back to the top of a page; label names it for tests only.
func newUp(label string, onTap func()) *navItem {
	const size = 44
	n := newDockIcon(label, theme.NewColoredResource(theme.MoveUpIcon(), colorNameAccent), fyne.NewSquareSize(size), onTap)
	n.body = glass(size/2, container.NewStack(n.light, container.New(iconSize(pageIcon), n.icon)))
	return n
}

func newDockIcon(label string, res fyne.Resource, light fyne.Size, onTap func()) *navItem {
	n := &navItem{label: label, res: res, icon: canvas.NewImageFromResource(res), light: canvas.NewRectangle(color.Transparent), onTap: onTap}
	n.light.CornerRadius = light.Height / 2
	n.light.SetMinSize(light)
	n.ExtendBaseWidget(n)
	return n
}

func (n *navItem) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(n.body) }

// Tapped lights the button up for a moment, as Fyne's own buttons do.
func (n *navItem) Tapped(*fyne.PointEvent) {
	if fyne.CurrentApp().Settings().ShowAnimations() {
		lit := theme.Color(theme.ColorNamePressed)
		fyne.NewAnimation(canvas.DurationStandard, func(done float32) {
			n.paint()
			if done < 1 {
				n.light.FillColor = blend(lit, n.light.FillColor, done)
				n.light.Refresh()
			}
		}).Start()
	}
	n.onTap()
}

// TappedSecondary is a long press on a phone, which takes any over 0.4 s for one, so a slow tap still counts.
func (n *navItem) TappedSecondary(e *fyne.PointEvent) {
	if n.onHold == nil {
		n.Tapped(e)
		return
	}
	n.onHold()
}

// blend is the colour part of the way from a to b.
func blend(a, b color.Color, part float32) color.Color {
	mix := func(x, y uint32) uint16 { return uint16(float32(x)*(1-part) + float32(y)*part) }
	r, g, bl, al := a.RGBA()
	r2, g2, bl2, al2 := b.RGBA()
	return color.RGBA64{R: mix(r, r2), G: mix(g, g2), B: mix(bl, bl2), A: mix(al, al2)}
}

func (n *navItem) MouseIn(*desktop.MouseEvent)    { n.hovered = true; n.paint() }
func (n *navItem) MouseMoved(*desktop.MouseEvent) {}
func (n *navItem) MouseOut()                      { n.hovered = false; n.paint() }

func (n *navItem) paint() {
	n.light.FillColor = color.Transparent
	switch {
	case n.active:
		n.light.FillColor = tinted(colorNameAccent)
	case n.hovered:
		n.light.FillColor = themeColor(theme.ColorNameHover)
	}
	n.light.Refresh()
}

// setActive paints a page's button in the accent colour while its page is shown, else muted.
func (n *navItem) setActive(on bool) {
	c := theme.ColorNamePlaceHolder
	if on {
		c = colorNameAccent
	}
	n.active = on
	n.icon.Resource = theme.NewColoredResource(n.res, c)
	n.text.Color = c
	n.text.TextStyle.Bold = on
	n.icon.Refresh()
	n.text.Refresh()
	n.paint()
}

// dockWidth is the widest the dock gets, dockGap how far it keeps off the page's edges and its coin off the pages.
const dockWidth, dockGap = 440, 8

// newDock floats the pages in a pill of glass and the coin on its own to the right of it, under status, which has a pane
// of its own.
func newDock(status fyne.CanvasObject, coin *navItem, pages ...fyne.CanvasObject) fyne.CanvasObject {
	const gap = dockGap
	pill := glass(coinSize/2, container.New(dockLayout{}, pages...))
	row := container.NewBorder(nil, nil, nil, container.New(layout.NewCustomPaddedLayout(0, 0, gap-theme.Padding(), 0), coin), pill)
	return container.New(layout.NewCustomPaddedLayout(0, gap, gap, gap), container.New(atMost(dockWidth), container.NewVBox(status, row)))
}

// atMost centres its one object, no wider than that: a dock across a whole desktop window sets its buttons far apart.
type atMost float32

func (atMost) MinSize(objs []fyne.CanvasObject) fyne.Size { return objs[0].MinSize() }

func (w atMost) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	width := min(size.Width, float32(w))
	objs[0].Resize(fyne.NewSize(width, size.Height))
	objs[0].Move(fyne.NewPos((size.Width-width)/2, 0))
}

// dockLayout puts the pages' buttons in equal columns and shrinks all captions alike until the longest fits its column
// with room to spare, so a narrow phone or a long translation never runs captions together or into the edge.
type dockLayout struct{}

func (dockLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objs {
		n := o.(*navItem)
		s.Width += pageIcon + theme.InnerPadding() // captions shrink, so only icons need the room
		s.Height = max(s.Height, n.MinSize().Height)
	}
	return s
}

func (dockLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	col := size.Width / float32(len(objs))
	room := col - 2*theme.InnerPadding()
	text := theme.CaptionTextSize()
	// Stepped down, not scaled: text width is not quite proportional to its size. Measured bold, as the active
	// page's caption is, so captions keep one size whichever page is shown.
	for text > 6 && slices.ContainsFunc(objs, func(o fyne.CanvasObject) bool {
		return fyne.MeasureText(o.(*navItem).label, text, fyne.TextStyle{Bold: true}).Width > room
	}) {
		text -= 0.5
	}
	for i, o := range objs {
		if t := o.(*navItem).text; t.TextSize != text {
			t.TextSize = text
			t.Refresh()
		}
		o.Move(fyne.NewPos(float32(i)*col, 0))
		o.Resize(fyne.NewSize(col, size.Height))
	}
}

// glass is a frosted pane with corners of radius r: what scrolls under it shows through blurred.
func glass(r float32, content fyne.CanvasObject) fyne.CanvasObject {
	blur := canvas.NewBlur(16)
	blur.CornerRadius = r
	tint := canvas.NewRectangle(themeColor(colorNameGlass))
	tint.CornerRadius = r
	tint.StrokeColor, tint.StrokeWidth = themeColor(colorNameGlassEdge), 1
	return container.NewStack(blur, tint, content)
}

var (
	// chartIcon is three bars for the Totals page; a coloured resource repaints its fill like a theme icon's.
	chartIcon = fyne.NewStaticResource("chart.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">`+
		`<path d="M4 13h4v7H4zM10 5h4v15h-4zM16 9h4v11h-4z" fill="#000"/></svg>`))
	// dotIcon marks a category without an icon by its colour on a button.
	dotIcon = fyne.NewStaticResource("dot.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#000"/></svg>`))
	// coinIcon is the hamster's gold coin with a plus: the dock's add button.
	coinIcon = fyne.NewStaticResource("coin.svg", []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" viewBox="0 0 48 48">%s%s%s%s</svg>`,
		circle(24, 24, 24, hamRim), circle(24, 24, 20.5, hamGold), bar(24, 15, 24, 33, 5, coinMark), bar(15, 24, 33, 24, 5, coinMark))))
)

const coinMark = "#7c4a03" // contrast ≥ 4.5 on the coin's gold
