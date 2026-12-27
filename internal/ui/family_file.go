package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"

	"greedster/internal/ledger"
)

// saveFamily saves the family on screen to a family file.
func (u *ui) saveFamily() {
	u.sealFamily(func(data []byte) {
		u.saveFile(sanitize(familyName(u.store))+"-"+time.Now().Format(time.DateOnly)+".greedster", data, func() {
			u.openDialog(dialog.NewInformation(tr("Сохранить файл семьи"),
				tr("Файл сохранён. Он откроется только с кодом семьи: храните код отдельно и от файла, и от этого устройства."), u.w))
		})
	})
}

// saveFile asks where data goes and calls saved once it is there whole, or says that it is not. It takes the data ready:
// the picked file is emptied before it is written, so what cannot be built must fail before the picker opens.
func (u *ui) saveFile(name string, data []byte, saved func()) {
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if w == nil && err == nil {
			return // cancelled
		}
		fyne.Do(func() { // Android's picker answers on a thread of its own
			u.behindProgress(tr("Сохраняю файл…"), func() func() { // a cloud folder takes its time
				if err == nil { // with an error the writer comes too, with no file in it
					err = writeWhole(w, data)
				}
				return func() {
					if err != nil {
						u.showError(fmt.Errorf(tr("Файл не сохранён: %w"), plain(err)))
						return
					}
					saved()
				}
			})
		})
	}, fileWindow{u.w})
	d.SetFileName(name)
	u.openDialog(d)
}

// writeWhole writes data, closes w, and reads the file back: Fyne on Android keeps an error at Close to itself, and a
// cloud folder fails there. Where w can tell, data is on disk by then: a flash drive may be pulled out right after.
func writeWhole(w fyne.URIWriteCloser, data []byte) error {
	_, err := w.Write(data)
	if f, ok := w.(interface{ Sync() error }); ok && err == nil {
		err = f.Sync()
	}
	if closed := w.Close(); err == nil { // a file that did not open, on Android known only now, says the same twice
		err = closed
	}
	if err != nil {
		return err
	}
	r, err := storage.Reader(w.URI())
	if err != nil {
		return err
	}
	defer r.Close()
	if got, err := io.ReadAll(r); err != nil {
		return err
	} else if !bytes.Equal(got, data) {
		return errors.New(tr("он записался не целиком, выберите другую папку"))
	}
	return nil
}

// sealFamily builds the family file off the UI goroutine behind a progress dialog and hands it to then on the
// UI goroutine, or shows why it could not.
func (u *ui) sealFamily(then func(data []byte)) {
	node := u.node
	u.behindProgress(tr("Готовлю файл…"), func() func() {
		data, err := node.File()
		return func() {
			if err != nil {
				u.showError(fileError(err))
				return
			}
			then(data)
		}
	})
}

// loadFamily merges a picked family file into its family off the UI goroutine behind a progress dialog and
// reports what changed on the UI goroutine.
func (u *ui) loadFamily(data []byte) {
	u.behindProgress(tr("Читаю файл…"), func() func() {
		store, changed, err := u.lan.LoadFile(data)
		return func() {
			if err != nil {
				u.showError(fileError(err))
				return
			}
			if changed == 0 {
				u.openDialog(dialog.NewInformation(tr("Загрузить из файла"), tr("Всё из этого файла здесь уже есть. Удалённое он не вернёт: для этого есть «Удалённые записи»."), u.w))
				return
			}
			u.openDialog(dialog.NewInformation(tr("Загрузить из файла"), fmt.Sprintf(tr("Загружено в семью «%s», обновлено записей: %d"), familyName(store), changed), u.w))
		}
	})
}

// fileError turns a family file error into what the person can do about it.
func fileError(err error) error {
	switch {
	case errors.Is(err, ledger.ErrOtherFamily):
		return errors.New(tr("Файл другой семьи или со старым кодом: он откроется только с тем кодом, с которым сохранён"))
	case errors.Is(err, ledger.ErrOtherVersion):
		return errors.New(tr("Файл сохранён более новой версией Greedster: обновите приложение"))
	case errors.Is(err, ledger.ErrTooBig):
		return errors.New(tr("Данных семьи больше, чем синхронизация передаёт за раз: нужна новая версия приложения"))
	case errors.Is(err, ledger.ErrDamaged):
		return errors.New(tr("Файл повреждён или скачан не целиком"))
	}
	return err
}

// sanitize turns a family's name into a file name on every OS: the characters Windows forbids become "-".
func sanitize(name string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
}
