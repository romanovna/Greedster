package ui

import (
	"errors"
	"fmt"
	"net"
	"net/url"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/storage"

	"greedster/internal/ledger"
)

// plain says what a person can do about an error of this device's own disk and files. One it does not know stays as it
// is, for whoever looks for its reason.
func plain(err error) error {
	switch {
	case errors.Is(err, ledger.ErrCodeLost): // first: it holds Windows' own reason, which may be no access
		return errors.New(tr("код семьи больше не читается на этом устройстве. Введите его ещё раз в настройках семьи: он есть на других её устройствах"))
	case ledger.DiskFull(err): // this and NoAccess before ErrBadBackup: such a backup may well be whole
		return errors.New(tr("на диске нет места, освободите его"))
	case ledger.NoAccess(err):
		return errors.New(tr("нет доступа к файлу или папке, проверьте права и место на диске"))
	case errors.Is(err, storage.ErrNotExists): // on Android any picked file that does not open
		return errors.New(tr("файл не открывается. Если он в облаке, проверьте интернет"))
	case errors.Is(err, ledger.ErrRestart):
		if fyne.CurrentDevice().IsMobile() { // Back leaves the app running
			return errors.New(tr("файл повреждён. Смахните Greedster из недавних приложений и откройте снова"))
		}
		return errors.New(tr("файл повреждён. Закройте Greedster и откройте снова"))
	case errors.Is(err, ledger.ErrBadBackup):
		return errors.New(tr("копия пропала или повреждена, выберите другую"))
	case ledger.Damaged(err): // after ErrBadBackup, which may hold the same of a backup
		return errors.New(tr("файл повреждён"))
	case errors.Is(err, ledger.ErrAlreadyIn):
		return errors.New(tr("Эта семья уже есть на устройстве"))
	case errors.Is(err, ledger.ErrDeleted):
		return errors.New(tr("запись удалили на другом устройстве"))
	}
	return err
}

// notSynced says why a sync with the device peer failed and what a person can do about it.
func notSynced(peer string, err error) string {
	if ledger.DiskFull(err) || ledger.NoAccess(err) { // here, not there: the device would only say ErrPeerFailed
		return fmt.Sprintf(tr("Записи с %s не сохранены на этом устройстве: %v"), peer, plain(err))
	}
	request, _ := errors.AsType[*url.Error](err)
	_, unnamed := errors.AsType[*net.DNSError](err)
	_, noPort := errors.AsType[*net.AddrError](err)
	switch {
	case request != nil && request.Op == "parse", noPort:
		err = errors.New(tr("неверный адрес, исправьте его в настройках"))
	case unnamed: // before Unreachable: a name server can time out too
		err = errors.New(tr("устройство с таким именем не найдено: оно выключено, спит или имя неверное"))
	case ledger.Refused(err):
		err = errors.New(tr("Greedster на нём не запущен"))
	case errors.Is(err, ledger.ErrPeerFailed):
		err = errors.New(tr("посмотрите, что пишет Greedster на нём"))
	case ledger.Unreachable(err): // off, asleep, on another network, behind a firewall or, on a phone, not on the screen
		err = errors.New(tr("откройте на нём Greedster, а если он открыт, проверьте сеть и брандмауэр"))
	case request != nil:
		err = request.Err // without the address of the request
	}
	return fmt.Sprintf(tr("Нет связи с %s: %v"), peer, err)
}
