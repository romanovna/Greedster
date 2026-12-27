package ui

import (
	"context"
	"fmt"

	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// listBackups reads the backups and restoreBackup goes back to one; end-to-end tests swap them to hold the work open.
var (
	listBackups   = (*ledger.Store).Backups
	restoreBackup = (*ledger.Store).Restore
)

// restore picks one of the daily backups (or an undo backup) to bring the family's entries back to.
func (u *ui) restore() {
	s := u.store
	u.behindCancel(tr("Читаю копии…"), func(ctx context.Context) func() {
		bs, err := listBackups(s, ctx)
		return func() {
			if err != nil {
				u.showError(err)
				return
			}
			if len(bs) == 0 {
				u.openDialog(dialog.NewInformation(tr("Восстановить из копии"), tr("Копий пока нет"), u.w))
				return
			}
			labels := make([]string, len(bs))
			for i, b := range bs {
				labels[i] = fmt.Sprintf(tr("%s · записей: %d"), backupDay(b), b.Entries)
				if b.Undo { // last: a narrow phone cuts the end off, and the count tells a nearly empty backup
					labels[i] += tr(" · до восстановления")
				}
			}
			pick := newPicker(labels)
			pick.SetSelectedIndex(0)
			u.showForm(tr("Восстановить из копии"), tr("Восстановить"), tr("Отмена"), nil, []*widget.FormItem{widget.NewFormItem(tr("Копия"), pick)}, func() error {
				u.confirmRestore(bs[pick.SelectedIndex()])
				return nil
			})
		}
	})
}

// confirmRestore spells out that the restore reaches every device, since it cannot be taken back other than by its undo backup.
func (u *ui) confirmRestore(b ledger.Backup) {
	now, _ := u.store.Count()
	msg := fmt.Sprintf(tr("В копии записей: %d, сейчас: %d."), b.Entries, now) + "\n\n" + fmt.Sprintf(tr("Записи на всех устройствах семьи станут такими, как в копии от %s: внесённые и загруженные позже удалятся, изменённые и удалённые вернутся. Текущие записи сохранятся отдельной копией, так что восстановление можно отменить."), backupDay(b))
	d := dialog.NewConfirm(tr("Восстановить записи семьи?"), msg, func(ok bool) {
		if !ok {
			return
		}
		s := u.store
		// No Cancel: the undo backup takes a restore back, and closing the window waits for the end of it.
		u.behindProgress(tr("Восстанавливаю записи…"), func() func() {
			err := restoreBackup(s, b.Path)
			return func() {
				if err != nil {
					u.showError(err)
					return
				}
				u.edited()
			}
		})
	}, u.w)
	d.SetConfirmText(tr("Восстановить"))
	d.SetDismissText(tr("Отмена"))
	u.openDialog(d)
}

// backupDay is "15 дек 2026" for a daily backup and "15 дек 2026, 15:30" for an undo backup: there may be several of a day.
func backupDay(b ledger.Backup) string {
	if b.Undo {
		return dayYear(b.Taken) + b.Taken.Format(", 15:04")
	}
	return dayYear(b.Taken)
}
