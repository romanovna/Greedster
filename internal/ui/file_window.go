package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// fileWindow is the window to open Fyne's file dialogs over. Fyne opens further windows over them past openDialog, writes
// some of their words into its code past its own translation, and its fields and lists drop Escape. So whatever opens over
// this window first gets the app's words, a way for Escape to close it, and the app's own fields. It can go once Fyne
// does all that itself.
type fileWindow struct {
	fyne.Window
	dismiss map[fyne.CanvasObject]func()      // ui.dismiss
	shown   map[fyne.Focusable]fyne.Focusable // the app's field in the place of each of Fyne's
}

func (u *ui) fileWindow() fileWindow {
	return fileWindow{u.w, u.dismiss, map[fyne.Focusable]fyne.Focusable{}}
}

func (w fileWindow) Canvas() fyne.Canvas { return fileCanvas{w.Window.Canvas(), w} }

type fileCanvas struct {
	fyne.Canvas
	w fileWindow
}

func (c fileCanvas) Overlays() fyne.OverlayStack { return fileOverlays{c.Canvas.Overlays(), c.w} }

// Focus puts the cursor in the field shown when Fyne asks for its own.
func (c fileCanvas) Focus(f fyne.Focusable) {
	if own := c.w.shown[f]; own != nil {
		f = own
	}
	c.Canvas.Focus(f)
}

type fileOverlays struct {
	fyne.OverlayStack
	w fileWindow
}

func (s fileOverlays) Add(overlay fyne.CanvasObject) {
	if w, ok := overlay.(fyne.Widget); ok {
		for _, o := range w.CreateRenderer().Objects() { // Fyne has no other way into its wrapper around a pop-up
			if p, ok := o.(*widget.PopUp); ok {
				s.w.adapt(p.Content)
				s.w.dismiss[overlay] = p.Hide // all that No, OK and Cancel do in these
			}
		}
	}
	s.OverlayStack.Add(overlay)
}

// adapt leaves the files and folders on the right alone: those are names.
func (w fileWindow) adapt(o fyne.CanvasObject) {
	switch o := o.(type) {
	case *fyne.Container:
		for _, inside := range o.Objects {
			w.adapt(inside)
		}
	case *container.Split:
		if folders, ok := o.Leading.(*widget.List); ok {
			o.Leading = w.folders(folders)
			o.Refresh()
		}
	case *container.Scroll:
		if name, ok := o.Content.(*widget.Entry); ok {
			o.Content = w.field(name)
			o.Refresh()
		}
	case *widget.Form:
		for _, it := range o.Items {
			if name, ok := it.Widget.(*widget.Entry); ok {
				it.Widget = w.field(name)
			}
		}
		o.Refresh()
	case *widget.Label:
		o.SetText(fileWord(o.Text))
	}
}

// field returns a field that passes Escape on, to show in the place of Fyne's own. Fyne goes on reading and writing its
// own, so each takes what the other gets.
func (w fileWindow) field(fynes *widget.Entry) *entry {
	e := newEntry()
	e.Text, e.PlaceHolder = fynes.Text, fynes.PlaceHolder
	e.OnChanged, e.OnSubmitted = fynes.SetText, fynes.OnSubmitted
	changed := fynes.OnChanged
	fynes.OnChanged = func(s string) {
		if changed != nil {
			changed(s)
		}
		if e.Text != s {
			e.SetText(s)
		}
	}
	w.shown[fynes] = e
	return e
}

// folderList passes Escape on to the window, like the fields in keys.go: a click on a row gives a list the focus.
type folderList struct{ widget.List }

func (l *folderList) TypedKey(e *fyne.KeyEvent) { typeInto(l, &l.List, e) }

// folders is field for the list of folders: what is selected in one is selected in the other.
func (w fileWindow) folders(fynes *widget.List) *folderList {
	l := &folderList{}
	l.Length, l.CreateItem = fynes.Length, fynes.CreateItem
	l.UpdateItem = func(id widget.ListItemID, item fyne.CanvasObject) {
		fynes.UpdateItem(id, item)
		w.adapt(item)
	}
	l.OnSelected = fynes.Select
	l.ExtendBaseWidget(l)

	open := fynes.OnSelected
	fynes.OnSelected, fynes.OnUnselected = nil, l.Select
	fynes.UnselectAll() // the only way to learn what is selected; l selects it in both again
	fynes.OnSelected = func(id widget.ListItemID) {
		l.Select(id)
		open(id)
	}
	fynes.OnUnselected = l.Unselect
	return l
}

// fileWord is s in the app's language, or s itself if it is not one of the words Fyne leaves in English.
func fileWord(s string) string {
	if name, ok := strings.CutPrefix(s, "Are you sure you want to overwrite the file\n"); ok {
		return fmt.Sprintf(tr("Файл с таким именем уже есть:\n%s"), strings.TrimSuffix(name, "?"))
	}
	switch s {
	case "Overwrite?":
		return tr("Заменить файл?")
	case "Cannot overwrite":
		return tr("Файл не сохранён")
	case "Files cannot replace a directory,\ncheck the file name and try again":
		return tr("Папка с таким именем уже есть.\nВведите другое имя файла.")
	case "Folder cannot be created":
		return tr("Папка не создана")
	case "Home":
		return tr("Личная папка")
	case "Computer":
		return tr("Компьютер")
	case "Desktop":
		return tr("Рабочий стол")
	case "Documents":
		return tr("Документы")
	case "Downloads":
		return tr("Загрузки")
	case "Music":
		return tr("Музыка")
	case "Pictures":
		return tr("Изображения")
	case "Videos":
		return tr("Видео")
	}
	return s
}
