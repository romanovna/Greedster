package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// fileWindow is the window to open Fyne's file dialogs over. Some of their words are written into Fyne's code, past its
// own translation, so whatever opens over this window first gets them in the app's language. It can go once Fyne
// translates them itself.
type fileWindow struct{ fyne.Window }

func (w fileWindow) Canvas() fyne.Canvas { return fileCanvas{w.Window.Canvas()} }

type fileCanvas struct{ fyne.Canvas }

func (c fileCanvas) Overlays() fyne.OverlayStack { return fileOverlays{c.Canvas.Overlays()} }

type fileOverlays struct{ fyne.OverlayStack }

func (s fileOverlays) Add(overlay fyne.CanvasObject) {
	if w, ok := overlay.(fyne.Widget); ok {
		for _, o := range w.CreateRenderer().Objects() { // Fyne has no other way into its wrapper around a pop-up
			if p, ok := o.(*widget.PopUp); ok {
				translateFileDialog(p.Content)
			}
		}
	}
	s.OverlayStack.Add(overlay)
}

// translateFileDialog leaves the files and folders on the right alone: those are names.
func translateFileDialog(o fyne.CanvasObject) {
	switch o := o.(type) {
	case *fyne.Container:
		for _, inside := range o.Objects {
			translateFileDialog(inside)
		}
	case *container.Split:
		translateFileDialog(o.Leading)
	case *widget.List:
		update := o.UpdateItem
		o.UpdateItem = func(id widget.ListItemID, item fyne.CanvasObject) {
			update(id, item)
			translateFileDialog(item)
		}
	case *widget.Label:
		o.SetText(fileWord(o.Text))
	}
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
