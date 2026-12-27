package ui

import (
	"image/color"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// kindToggle is the entry form's type switch: a minus for an expense and a plus for income, one half each.
type kindToggle struct {
	widget.BaseWidget
	kinds     []string
	Selected  string
	onChanged func(string)
	segments  []*kindSegment
}

func newKindToggle(kinds []string, onChanged func(string)) *kindToggle {
	k := &kindToggle{kinds: kinds, onChanged: onChanged}
	k.segments = []*kindSegment{ // kindLabels order: expense, income
		newKindSegment(kinds[0], theme.ContentRemoveIcon(), colorNameExpense, k),
		newKindSegment(kinds[1], theme.ContentAddIcon(), colorNameIncome, k),
	}
	k.Selected = kinds[0]
	k.segments[0].setSelected(true)
	k.ExtendBaseWidget(k)
	return k
}

// SetSelected picks one segment, paints the pair and reports the new one, as Fyne's radio group does.
func (k *kindToggle) SetSelected(option string) {
	if option == k.Selected || !slices.Contains(k.kinds, option) {
		return
	}
	k.Selected = option
	for _, seg := range k.segments {
		seg.setSelected(seg.label == option)
	}
	if k.onChanged != nil {
		k.onChanged(option)
	}
}

func (k *kindToggle) CreateRenderer() fyne.WidgetRenderer {
	objs := make([]fyne.CanvasObject, len(k.segments))
	for i, seg := range k.segments {
		objs[i] = seg
	}
	return widget.NewSimpleRenderer(container.NewGridWithColumns(len(objs), objs...))
}

// kindSegment is one half of the kind switch: its icon and caption on a rounded tint, its own colour while picked.
type kindSegment struct {
	widget.BaseWidget
	label  string
	res    fyne.Resource
	color  fyne.ThemeColorName
	toggle *kindToggle
	bg     *canvas.Rectangle
	icon   *canvas.Image
	text   *colorText
}

func newKindSegment(label string, res fyne.Resource, c fyne.ThemeColorName, k *kindToggle) *kindSegment {
	s := &kindSegment{
		label: label, res: res, color: c, toggle: k,
		bg:   canvas.NewRectangle(color.Transparent),
		icon: canvas.NewImageFromResource(res),
		text: newColorText(label, theme.ColorNamePlaceHolder),
	}
	s.bg.CornerRadius = 10
	// As tall as a radio row, so the form keeps fitting a phone screen.
	s.bg.SetMinSize(fyne.NewSize(0, fyne.MeasureText("0", theme.TextSize(), fyne.TextStyle{}).Height+2*theme.InnerPadding()))
	s.icon.FillMode = canvas.ImageFillContain
	s.ExtendBaseWidget(s)
	s.setSelected(false)
	return s
}

func (s *kindSegment) Tapped(*fyne.PointEvent) { s.toggle.SetSelected(s.label) }

func (s *kindSegment) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(s.bg, container.NewCenter(container.NewHBox(container.New(iconSize(theme.IconInlineSize()), s.icon), s.text))))
}

// setSelected paints s as picked in its own colour, or muted on an input field's background.
func (s *kindSegment) setSelected(on bool) {
	c := theme.ColorNamePlaceHolder
	var fill color.Color = themeColor(theme.ColorNameInputBackground) // a field's tint, so the other half reads as tappable
	if on {
		c = s.color
		fill = faded(s.color)
	}
	s.bg.FillColor = fill
	s.icon.Resource = theme.NewColoredResource(s.res, c)
	s.text.Color = c
	s.text.TextStyle.Bold = on
	s.bg.Refresh()
	s.icon.Refresh()
	s.text.Refresh()
}
