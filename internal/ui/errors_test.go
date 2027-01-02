package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"fyne.io/fyne/v2/storage"

	"greedster/internal/ledger"
)

// inBoth checks what say answers in either language.
func inBoth(t *testing.T, cause error, say func() string, ru, en string) {
	t.Helper()
	defer func(l string) { language = l }(language)
	for lang, want := range map[string]string{"ru": ru, "en": en} {
		language = lang
		if got := say(); got != want {
			t.Errorf("%s: %v reads %q, want %q", lang, cause, got, want)
		}
	}
}

// TestPlain: what is wrong with this device's own files is told in the app's language. A cause the app does not know is
// shown as it came. Which answers of the system mean which cause is ledger's to test.
func TestPlain(t *testing.T) {
	check := func(err error, ru, en string) {
		t.Helper()
		inBoth(t, err, func() string { return plain(err).Error() }, ru, en)
	}
	garbage := filepath.Join(t.TempDir(), "greedster.db")
	if err := os.WriteFile(garbage, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, damaged := ledger.Open(garbage)
	check(damaged, "файл повреждён", "the file is damaged")
	check(errors.Join(ledger.ErrRestart, damaged), "файл повреждён. Закройте Greedster и откройте снова", "the file is damaged. Close Greedster and open it again")
	check(errors.Join(ledger.ErrBadBackup, damaged), "копия пропала или повреждена, выберите другую", "the backup is gone or damaged, choose another one")
	check(errors.Join(storage.ErrNotExists), "файл не открывается. Если он в облаке, проверьте интернет", "the file does not open. If it is in a cloud, check the internet connection")
	denied := syscall.EACCES
	if runtime.GOOS == "windows" {
		denied = 5 // as Windows itself answers
	}
	check(fmt.Errorf("%w: %w", ledger.ErrCodeLost, denied), "код семьи больше не читается на этом устройстве. Введите его ещё раз в настройках семьи: он есть на других её устройствах",
		"the family code can no longer be read on this device. Enter it again in the family's settings: its other devices have it")
	check(errors.New("boom"), "boom", "boom")
	if runtime.GOOS != "windows" { // there these numbers are Go's own, which no system call answers with
		check(errors.Join(ledger.ErrBadBackup, &fs.PathError{Op: "write", Err: syscall.ENOSPC}), "на диске нет места, освободите его", "the disk is full, free some space")
		check(errors.Join(ledger.ErrBadBackup, &fs.PathError{Op: "open", Err: syscall.EACCES}),
			"нет доступа к файлу или папке, проверьте права и место на диске", "no access to the file or folder, check its permissions and the free space")
	}
	if err := plain(nil); err != nil {
		t.Errorf("no error reads %v", err)
	}
}

// TestNotSynced: a sync that failed says whose trouble it is, and nothing of the request.
func TestNotSynced(t *testing.T) {
	check := func(err error, ru, en string) {
		t.Helper()
		inBoth(t, err, func() string { return notSynced("roma", err) }, ru, en)
	}
	post := func(err error) error { return &url.Error{Op: "Post", URL: "http://roma:47231/v4/sync", Err: err} }
	_, typo := http.NewRequest(http.MethodPost, "http://roma:abc/v4/sync", nil)
	_, far := net.Dial("tcp", "127.0.0.1:99999")
	for _, err := range []error{typo, post(far)} {
		check(err, "Нет связи с roma: неверный адрес, исправьте его в настройках", "Cannot reach roma: wrong address, correct it in the settings")
	}
	check(post(&net.DNSError{Name: "roma", IsTimeout: true}), "Нет связи с roma: устройство с таким именем не найдено: оно выключено, спит или имя неверное",
		"Cannot reach roma: no device of this name is found: it is off, asleep or the name is wrong")
	check(post(context.DeadlineExceeded), "Нет связи с roma: откройте на нём Greedster, а если он открыт, проверьте сеть и брандмауэр",
		"Cannot reach roma: open Greedster there, and if it is open, check the network and the firewall")
	check(fmt.Errorf("%w: peer answered 500", ledger.ErrPeerFailed), "Нет связи с roma: посмотрите, что пишет Greedster на нём", "Cannot reach roma: see what Greedster says there")
	check(post(errors.New("connection reset by peer")), "Нет связи с roma: connection reset by peer", "Cannot reach roma: connection reset by peer")
	if runtime.GOOS != "windows" {
		check(post(&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}), "Нет связи с roma: Greedster на нём не запущен", "Cannot reach roma: Greedster is not running there")
		check(&fs.PathError{Op: "write", Err: syscall.ENOSPC}, "Записи с roma не сохранены на этом устройстве: на диске нет места, освободите его",
			"Entries from roma are not saved on this device: the disk is full, free some space")
	}
}
