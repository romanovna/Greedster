package ui

// End-to-end scenarios for family files: one device saves the family's ledger to a file, another that never synced loads it. Same devices and helpers as e2e_test.go.

import (
	"bytes"
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynelang "fyne.io/fyne/v2/lang"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/storage/repository"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// TestFileErrors: each way a file fails tells the person what to do about it.
func TestFileErrors(t *testing.T) {
	language = "ru"
	for err, want := range map[error]string{
		ledger.ErrOtherFamily:  "другой семьи или со старым кодом",
		ledger.ErrOtherVersion: "обновите приложение",
		ledger.ErrTooBig:       "Данных семьи больше",
		ledger.ErrDamaged:      "повреждён или скачан не целиком",
	} {
		if got := fileError(err).Error(); !strings.Contains(got, want) {
			t.Errorf("%v reads as %q, want it to say %q", err, got, want)
		}
	}
}

// loadFamilyFile feeds a family file as the picker does, waits for the background load and dismisses its dialog.
func (d *device) loadFamilyFile(data []byte) string {
	d.t.Helper()
	if err := d.u.importFrom(data); err != nil {
		d.t.Fatal(err)
	}
	d.u.parsing.Wait()
	top := d.w.Canvas().Overlays().Top()
	if top == nil {
		d.t.Fatal("loading a family file shows no dialog")
	}
	msg := texts(top)
	ok := find[*widget.Button](top, func(b *widget.Button) bool { return b.Text == "ОК" })
	if ok == nil {
		d.t.Fatalf("loading a family file leaves no OK button: %s", msg)
	}
	test.Tap(ok)
	return msg
}

// saveFamilyFile stands in for pressing Save in the family file's save picker and returns the sealed bytes.
func (d *device) saveFamilyFile() []byte {
	d.t.Helper()
	var data []byte
	d.u.sealFamily(func(b []byte) { data = b })
	d.u.parsing.Wait()
	if len(data) == 0 {
		d.t.Fatal("no family file was built")
	}
	return data
}

// pickSave presses Save in the save picker, which offers the file's name in the home folder, and waits for the file.
func (d *device) pickSave() {
	d.t.Helper()
	save := find(d.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
	if save == nil {
		d.t.Fatal("no Save button in the picker")
	}
	test.Tap(save)
	d.u.parsing.Wait()
}

func TestE2EFamilyFileRoundTrip(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.fetchRates(time.Now().Format(time.DateOnly))
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Заметка", "рынок"})
	papa.add(field{"Категория", "Кот"}, field{"Сумма", "700"})
	file := papa.saveFamilyFile()

	// Mama never synced: the file alone brings the entries and the rate.
	mama := install(t, "Мама", family, "Русский")
	mama.want(mama.loadFamilyFile(file), "Загружено в семью «Без названия 3A3W», обновлено записей: 2")
	mama.wantRow("Продукты", "Папа", "рынок", "1 500,00 RUB")
	mama.wantRow("Кот", "Папа", "700,00 RUB")
	mama.want(mama.u.balance.String(), "-2 200,00 ₽", "-27,50 $")

	// The same file again changes nothing.
	mama.want(mama.loadFamilyFile(file), "Всё из этого файла здесь уже есть")

	// Mama edits and adds entries; her file brings them to Papa, and both show the same rows.
	mama.add(field{"Категория", "Здоровье"}, field{"Сумма", "450"}, field{"Заметка", "аптека"})
	mama.open("Кот")
	mama.form(field{"Сумма", "900"})
	back := mama.saveFamilyFile()
	papa.want(papa.loadFamilyFile(back), "обновлено записей: 2")
	papa.wantRow("Кот", "Папа", "900,00 RUB")
	papa.wantRow("Здоровье", "Мама", "аптека", "450,00 RUB")
	for _, d := range []*device{papa, mama} {
		if n := len(d.rows()); n != 3 {
			t.Errorf("%d rows, want 3", n)
		}
	}
}

// TestE2EFamilyFileSavedThroughPicker: Save in the picker writes the whole file under the family's name, whatever
// characters that has, and the app says the code opens it.
func TestE2EFamilyFileSavedThroughPicker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home) // the picker starts there
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.SetTitle("Ивановы/дача"); err != nil {
		t.Fatal(err)
	}

	papa.u.saveFamily()
	papa.u.parsing.Wait()
	papa.pickSave()
	papa.want(texts(papa.screen()), "Файл сохранён. Он откроется только с кодом семьи")

	data, err := os.ReadFile(filepath.Join(home, "Ивановы-дача-"+time.Now().Format(time.DateOnly)+".greedster"))
	if err != nil {
		t.Fatal(err)
	}
	mama := install(t, "Мама", family, "Русский")
	mama.want(mama.loadFamilyFile(data), "Загружено в семью «Ивановы/дача»")
	mama.wantRow("Продукты", "Папа", "1 500,00 RUB")
}

// TestE2EFileDialogSpeaksTheAppsLanguage: what Fyne's file dialogs say past Fyne's own translation is in the app's
// language too: the folders on the left, the question about a file that is already there, and the refusals.
func TestE2EFileDialogSpeaksTheAppsLanguage(t *testing.T) {
	for lang, say := range map[string]struct {
		folders                                       []string
		fileThere, yes, no, folderThere, noFolder, ok string
	}{
		"Русский": {
			[]string{"Личная папка", "Компьютер", "Рабочий стол", "Документы", "Загрузки", "Музыка", "Изображения", "Видео"},
			"Файл с таким именем уже есть:\n", "Да", "Нет", "Папка с таким именем уже есть.\nВведите другое имя файла.", "Папка не создана", "ОК",
		},
		"English": {
			[]string{"Home", "Computer", "Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos"},
			"There is already a file with this name:\n", "Yes", "No", "A folder has this name already.\nEnter another file name.", "The folder is not created", "OK",
		},
	} {
		t.Run(lang, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", "") // it may name other folders
			for _, folder := range []string{"Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos"} {
				if err := os.Mkdir(filepath.Join(home, folder), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			test.NewTempApp(t)
			papa := install(t, "Папа", family, lang)
			if err := papa.u.store.SetTitle("Дом"); err != nil {
				t.Fatal(err)
			}
			name := "Дом-" + time.Now().Format(time.DateOnly) + ".greedster"
			at := filepath.Join(home, name)
			openSave := func() {
				t.Helper()
				papa.u.saveFamily()
				papa.u.parsing.Wait()
				papa.wantFolders(say.folders)
			}

			// A folder has the name already: nothing is saved, and the picker waits for another name.
			if err := os.Mkdir(at, 0o700); err != nil {
				t.Fatal(err)
			}
			openSave()
			papa.pickSave()
			papa.want(texts(papa.screen()), tr("Файл не сохранён"), say.folderThere)
			papa.tap(say.ok)
			papa.tap(tr("Отмена"))
			if err := os.Remove(at); err != nil {
				t.Fatal(err)
			}

			// A file has it: No keeps the old one, Yes puts the new one in its place.
			old := []byte("saved in the morning")
			if err := os.WriteFile(at, old, 0o600); err != nil {
				t.Fatal(err)
			}
			openSave()
			papa.pickSave()
			papa.want(texts(papa.screen()), tr("Заменить файл?"), say.fileThere+name+" | ")
			papa.tap(say.no)
			if got, err := os.ReadFile(at); err != nil || !bytes.Equal(got, old) {
				t.Fatalf("after No the old file is %q, %v", got, err)
			}
			papa.pickSave()
			papa.tap(say.yes)
			papa.u.parsing.Wait()
			papa.tap(say.ok)
			if got, err := os.ReadFile(at); err != nil || !ledger.IsFamilyFile(got) {
				t.Fatalf("after Yes the file is %q, %v", got, err)
			}

			// The picker of a file to import has the same folders. A file stands where the new folder would go.
			papa.u.importFile()
			papa.tap(tr("Выбрать файл"))
			papa.wantFolders(say.folders)
			test.Tap(find(papa.screen(), func(b *widget.Button) bool { return b.Icon == theme.FolderNewIcon() }))
			find[*entry](papa.screen(), nil).SetText(name + "/2026")
			papa.tap(fynelang.L("Create Folder"))
			papa.want(texts(papa.screen()), say.noFolder)
		})
	}
}

// TestE2EEscapeInFileWindows: Escape closes one window of the file picker at a time, as its No, OK or Cancel does,
// with the cursor in a name and after a click on a folder too. What was typed or picked is still the name saved under.
func TestE2EEscapeInFileWindows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "") // it may name other folders
	documents := filepath.Join(home, "Documents")
	if err := os.Mkdir(documents, 0o700); err != nil {
		t.Fatal(err)
	}
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	if err := papa.u.store.SetTitle("Дом"); err != nil {
		t.Fatal(err)
	}
	name := "Дом-" + time.Now().Format(time.DateOnly) + ".greedster"
	canvas := papa.w.Canvas()
	openSave := func() {
		t.Helper()
		papa.u.saveFamily()
		papa.u.parsing.Wait()
	}
	escape := func(what string, left int) {
		t.Helper()
		papa.key(fyne.KeyEscape)
		if n := len(canvas.Overlays().List()); n != left {
			t.Fatalf("Escape on %s leaves %d windows open, want %d: %s", what, n, left, texts(papa.screen()))
		}
	}
	click := func(label string) {
		t.Helper()
		l := find(papa.screen(), func(l *widget.Label) bool { return l.Text == label })
		if l == nil {
			t.Fatalf("no %q in the picker: %s", label, texts(papa.screen()))
		}
		test.TapCanvas(canvas, fyne.CurrentApp().Driver().AbsolutePositionForObject(l).AddXY(2, 2))
	}

	openSave()
	if field := find[*entry](papa.screen(), nil); canvas.Focused() != fyne.Focusable(field) {
		t.Errorf("the save window opens with the cursor in %T, not in the name", canvas.Focused())
	}
	escape("the save window, the cursor in the name", 0)
	for _, folder := range []string{"Личная папка", "Документы"} { // the first is open already
		openSave()
		click(folder)
		escape("the save window after a click on "+folder, 0)
	}
	papa.u.importFile()
	papa.tap("Выбрать файл")
	click("Личная папка")
	escape("the window to pick a file after a click on a folder", 0)

	// A folder has the name already.
	at := filepath.Join(home, name)
	if err := os.Mkdir(at, 0o700); err != nil {
		t.Fatal(err)
	}
	openSave()
	papa.pickSave()
	papa.want(texts(papa.screen()), "Папка с таким именем уже есть")
	escape("«Файл не сохранён»", 1)
	escape("the save window under it", 0)
	if err := os.Remove(at); err != nil {
		t.Fatal(err)
	}

	// A file has it: Escape keeps the old one.
	old := []byte("saved in the morning")
	if err := os.WriteFile(at, old, 0o600); err != nil {
		t.Fatal(err)
	}
	openSave()
	papa.pickSave()
	papa.want(texts(papa.screen()), "Заменить файл?")
	escape("«Заменить файл?»", 1)
	if got, err := os.ReadFile(at); err != nil || !bytes.Equal(got, old) {
		t.Fatalf("after Escape the old file is %q, %v", got, err)
	}

	newFolder := func() {
		t.Helper()
		test.Tap(find(papa.screen(), func(b *widget.Button) bool { return b.Icon == theme.FolderNewIcon() }))
	}
	newFolder()
	escape("«Новая папка»", 1)
	newFolder()
	canvas.FocusNext()
	test.Type(canvas.Focused(), "Архив")
	escape("«Новая папка», the cursor in the name", 1)
	if _, err := os.Stat(filepath.Join(home, "Архив")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Escape made the folder: %v", err)
	}
	newFolder()
	canvas.FocusNext()
	test.Type(canvas.Focused(), name+"/2026") // a file stands there
	papa.tap(fynelang.L("Create Folder"))
	papa.want(texts(papa.screen()), "Папка не создана")
	escape("«Папка не создана»", 1)

	// The name typed after all that, before the one offered, is the one saved under, and Enter saves.
	canvas.Focus(find[*entry](papa.screen(), nil)) // a click on a button took the cursor out of it
	test.Type(canvas.Focused(), "Наш ")
	papa.key(fyne.KeyReturn)
	papa.u.parsing.Wait()
	papa.want(texts(papa.screen()), "Файл сохранён")
	if got, err := os.ReadFile(filepath.Join(home, "Наш "+name)); err != nil || !ledger.IsFamilyFile(got) {
		t.Errorf("the file under the typed name is %q, %v", got, err)
	}
	escape("«Файл сохранён»", 0)

	// A file picked on the right gives its name to the field.
	openSave()
	picked := find[*entry](papa.screen(), nil)
	picked.SetText("")
	click(strings.TrimSuffix(name, ".greedster"))
	if picked.Text != name {
		t.Errorf("the field says %q after a click on %s", picked.Text, name)
	}

	// A folder picked on the left is the one saved in, and going away from it and back works.
	for _, folder := range []string{"Документы", "Личная папка", "Документы"} {
		click(folder)
	}
	papa.pickSave()
	papa.want(texts(papa.screen()), "Файл сохранён")
	if got, err := os.ReadFile(filepath.Join(documents, name)); err != nil || !ledger.IsFamilyFile(got) {
		t.Errorf("the file in the folder picked is %q, %v", got, err)
	}
	escape("«Файл сохранён»", 0)

	// The left side shows the folder open, also one gone into on the right, and leads back home from it.
	openSave()
	lit := func(row int) {
		t.Helper()
		l := find[*folderList](papa.screen(), nil)
		open := l.OnSelected
		l.OnSelected = func(int) { t.Errorf("row %d on the left is not the one lit", row) } // silent for the one that is
		l.Select(row)
		l.OnSelected = open
	}
	lit(2) // «Документы», where the last file went
	for _, to := range []struct {
		folder string
		row    int
	}{{"Личная папка", 0}, {"Documents", 2}, {"Личная папка", 0}} {
		click(to.folder)
		lit(to.row)
	}
	find[*entry](papa.screen(), nil).SetText("Дома.greedster")
	papa.pickSave()
	if _, err := os.Stat(filepath.Join(home, "Дома.greedster")); err != nil {
		t.Errorf("a click on the home folder did not go back there: %v", err)
	}
}

// wantFolders wants the list of folders to go to in the file picker on screen to be exactly this.
func (d *device) wantFolders(want []string) {
	d.t.Helper()
	var got []string
	walk(find[*folderList](d.screen(), nil), func(o fyne.CanvasObject) bool {
		if l, ok := o.(*widget.Label); ok {
			got = append(got, l.Text)
		}
		return false
	})
	if !slices.Equal(got, want) {
		d.t.Errorf("the picker's folders are %q, want %q", got, want)
	}
}

// TestE2EFamilyFileOfLostDevice: the only device is lost and its file is loaded on a new one. The lost one must not
// pass for a device that still keeps the entries, or leaving the family would promise they stay somewhere.
func TestE2EFamilyFileOfLostDevice(t *testing.T) {
	test.NewTempApp(t)
	lost := install(t, "Папа", family, "Русский")
	lost.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	file := lost.saveFamilyFile()

	found := install(t, "Папа", family, "Русский")
	found.want(found.loadFamilyFile(file), "Загружено в семью")
	found.wantRow("Продукты", "Папа", "1 500,00 RUB")
	found.leave("Потом записи пропадут навсегда: других устройств у семьи не видно")
}

// TestE2EFamilyFileNotSaved: a folder that takes no files gives one clear error, never «Файл сохранён».
func TestE2EFamilyFileNotSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into any folder")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	if err := os.Chmod(home, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o700) }) // or t.TempDir cannot delete the caches that Fyne left there
	papa.u.saveFamily()
	papa.u.parsing.Wait()
	papa.pickSave()
	msg := texts(papa.screen())
	papa.want(msg, "Файл не сохранён", "нет доступа к файлу или папке, проверьте права и место на диске")
	if strings.Contains(msg, "permission denied") || strings.Contains(msg, "invalid argument") {
		t.Errorf("the error says more than what went wrong: %q", msg)
	}
}

// cloudFolder keeps half of a file and says nothing, as Fyne on Android does when a cloud folder fails.
type cloudFolder struct{ folder }

type folder interface {
	repository.WritableRepository
	repository.ListableRepository
	repository.HierarchicalRepository
}

func (c cloudFolder) Writer(u fyne.URI) (fyne.URIWriteCloser, error) {
	w, err := c.folder.Writer(u)
	return halfFile{w}, err
}

type halfFile struct{ fyne.URIWriteCloser }

func (f halfFile) Write(b []byte) (int, error) {
	_, err := f.URIWriteCloser.Write(b[:len(b)/2])
	return len(b), err
}

// TestE2EFileCutShort: a file that did not get there whole is never said to be saved, though every write went well.
func TestE2EFileCutShort(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	whole, err := repository.ForScheme("file")
	if err != nil {
		t.Fatal(err)
	}
	repository.Register("file", cloudFolder{whole.(folder)})
	t.Cleanup(func() { repository.Register("file", whole) })

	for name, save := range map[string]func(){"family file": papa.u.saveFamily, "CSV": papa.u.exportCSV} {
		save()
		papa.u.parsing.Wait()
		papa.pickSave()
		msg := texts(papa.screen())
		if !strings.Contains(msg, "Файл не сохранён") || strings.Contains(msg, "Файл сохранён") {
			t.Errorf("half of the %s got there, and the app says %q", name, msg)
		}
		papa.key(fyne.KeyEscape)
	}
}

// flashDrive fails as a full or pulled out one does, at any step on the way to the disk.
type flashDrive struct {
	fyne.URIWriteCloser
	write, sync, close error
}

func (f flashDrive) Write(b []byte) (int, error) {
	n, err := f.URIWriteCloser.Write(b)
	return n, errors.Join(err, f.write)
}
func (f flashDrive) Sync() error  { return f.sync }
func (f flashDrive) Close() error { return errors.Join(f.URIWriteCloser.Close(), f.close) }

// TestWriteWhole: «Файл сохранён» may be the word a person wipes a laptop on, so no failure on the way to the disk is lost.
func TestWriteWhole(t *testing.T) {
	test.NewTempApp(t)
	at := storage.NewFileURI(filepath.Join(t.TempDir(), "ledger"))
	full := errors.New("no space left on device")
	for _, f := range []flashDrive{{write: full}, {sync: full}, {close: full}, {}} {
		w, err := storage.Writer(at)
		if err != nil {
			t.Fatal(err)
		}
		f.URIWriteCloser = w
		if err, want := writeWhole(f, []byte("ledger")), cmp.Or(f.write, f.sync, f.close); !errors.Is(err, want) {
			t.Errorf("%+v: %v, want %v", f, err, want)
		}
	}
}

// TestE2EFamilyFileAfterNewCode: a new code leaves the files saved before to the old one, and the question about it says so.
func TestE2EFamilyFileAfterNewCode(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	old := papa.saveFamilyFile()

	papa.familySettings()
	papa.submit(field{"Код семьи", ""})
	papa.want(texts(papa.screen()), "Файлы семьи, сохранённые раньше, откроются только со старым кодом")
	papa.tap("Та же семья — записи остаются")
	papa.want(papa.loadFamilyFile(old), "со старым кодом")

	mama := install(t, "Мама", papa.code(), "Русский")
	mama.loadFamilyFile(papa.saveFamilyFile())
	mama.wantRow("Продукты", "Папа")
}

func TestE2EFamilyFileIsNotForNeighbour(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	file := papa.saveFamilyFile()

	neighbour := install(t, "Сосед", "", "Русский")
	before, err := neighbour.u.store.All()
	if err != nil {
		t.Fatal(err)
	}
	msg := neighbour.loadFamilyFile(file)
	neighbour.want(msg, "Файл другой семьи или со старым кодом: он откроется только с тем кодом, с которым сохранён")
	after, err := neighbour.u.store.All()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, after) {
		t.Fatalf("another family's file changed the neighbour's store: %+v", after)
	}
	if n := len(neighbour.rows()); n != 0 {
		t.Errorf("neighbour shows %d rows after refusing the file, want 0", n)
	}
}

func TestE2EFilesPageOffersFamilyFile(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.tap("Настройки")
	menu := strings.Join(papa.screenTexts(), " | ")
	for _, want := range []string{"Выгрузить в CSV", "Сохранить файл семьи", "Загрузить из файла", "Восстановить из копии"} {
		if !strings.Contains(menu, want) {
			t.Errorf("settings offer %q, missing %q", menu, want)
		}
	}

	papa.tap("Загрузить из файла")
	papa.want(texts(papa.screen()), "Выписка банка", "Таблица CSV", "Файл семьиСохранённый в Greedster на другом устройстве или ваша копия")
	papa.tap("Отмена")
}

// slowFolder hands out the file it is asked for as one that takes its time.
type slowFolder struct {
	folder
	file *slowFile
}

func (s slowFolder) Reader(u fyne.URI) (fyne.URIReadCloser, error) {
	r, err := s.folder.Reader(u)
	if err != nil {
		return r, err // as it is: Fyne gives a reader along with the error
	}
	s.file.URIReadCloser = r
	return s.file, nil
}

// slowFile tells of each Read under way and holds it until the test answers. A second Close panics.
type slowFile struct {
	fyne.URIReadCloser
	asked  chan struct{}
	answer chan error
	closed chan struct{}
}

func (f *slowFile) Read(p []byte) (int, error) {
	f.asked <- struct{}{}
	if err := <-f.answer; err != nil {
		return 0, err
	}
	return f.URIReadCloser.Read(p[:min(len(p), 40)])
}

func (f *slowFile) Close() error {
	defer close(f.closed)
	return f.URIReadCloser.Close()
}

// in10s fails the test unless done comes within 10 s.
func in10s(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal(what)
	}
}

// free runs f, which a slow file must not hold up.
func free(t *testing.T, f func(), what string) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	in10s(t, done, what)
}

// TestE2EFilePickedFromSlowFolder: while a cloud folder hands out the file picked, the window is free and says that it
// is read. Whatever the folder answers after Cancel or once the window is closed, nothing is imported or shown.
func TestE2EFilePickedFromSlowFolder(t *testing.T) {
	whole, err := repository.ForScheme("file")
	if err != nil {
		t.Fatal(err)
	}
	table := "Дата;Тип;Категория;Сумма;Валюта\n" + time.Now().Format("02.01.2006") + ";Расход;Кот;250;RUB\n"
	// pick chooses a file holding data in the app's own picker, which its Open button then hands over.
	pick := func(t *testing.T, data string) (papa *device, f *slowFile, open *widget.Button, path string) {
		home := t.TempDir()
		t.Setenv("HOME", home) // the picker starts there
		path = filepath.Join(home, "table.csv")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		test.NewTempApp(t)
		papa = install(t, "Папа", family, "Русский")
		f = &slowFile{asked: make(chan struct{}), answer: make(chan error), closed: make(chan struct{})}
		repository.Register("file", slowFolder{whole.(folder), f})
		t.Cleanup(func() { repository.Register("file", whole) })
		t.Cleanup(func() { // a Read still held in a failed test would hold up the device's stop
			close(f.answer)
			go func() {
				for range f.asked {
				}
			}()
		})

		papa.u.importFile()
		papa.tap("Выбрать файл")
		file := find(papa.screen(), func(o fyne.CanvasObject) bool {
			_, ok := o.(fyne.Tappable)
			return ok && strings.HasPrefix(texts(o), "table")
		})
		if file == nil {
			t.Fatalf("no file to pick: %s", texts(papa.screen()))
		}
		test.Tap(file.(fyne.Tappable))
		return papa, f, find(papa.screen(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance }), path
	}
	// start opens such a file and returns with its first Read under way.
	start := func(t *testing.T, data string) (*device, *slowFile) {
		t.Helper()
		papa, f, open, _ := pick(t, data)
		opened := make(chan struct{})
		go func() { test.Tap(open); close(opened) }()
		in10s(t, f.asked, "the file is not read")
		in10s(t, opened, "the read holds the UI goroutine: the window would hang")
		papa.want(texts(papa.screen()), "Читаю файл…", "[Отмена]")
		return papa, f
	}
	// finish answers every Read until the file is closed.
	finish := func(t *testing.T, papa *device, f *slowFile) {
		t.Helper()
		for {
			f.answer <- nil
			select {
			case <-f.asked:
			case <-f.closed:
				papa.u.parsing.Wait()
				return
			case <-time.After(10 * time.Second):
				t.Fatal("the file stays open")
			}
		}
	}
	// nothing wants an empty screen and no entries.
	nothing := func(t *testing.T, papa *device) {
		t.Helper()
		if top := papa.w.Canvas().Overlays().Top(); top != nil {
			t.Errorf("the screen shows %s", texts(top))
		}
		if n, err := papa.u.store.Count(); n != 0 || err != nil {
			t.Errorf("%d entries, %v, want none", n, err)
		}
	}
	// dropped answers the Read nobody waits for any more: it is the last one, and leaves no trace.
	dropped := func(t *testing.T, papa *device, f *slowFile) {
		t.Helper()
		f.answer <- nil
		select {
		case <-f.closed:
		case <-f.asked:
			t.Fatal("the file is read on though nobody waits for it")
		case <-time.After(10 * time.Second):
			t.Fatal("the file stays open")
		}
		papa.u.parsing.Wait()
		nothing(t, papa)
	}

	t.Run("read whole", func(t *testing.T) {
		papa, f := start(t, table)
		finish(t, papa, f)
		papa.want(texts(papa.screen()), "Записей в файле: 1. Загрузить?")
		papa.want(papa.confirm(), "Добавлено: 1, уже были: 0")
		if top := papa.w.Canvas().Overlays().Top(); top != nil {
			t.Errorf("after the import the screen shows %s", texts(top))
		}
		papa.wantRow("Кот", "250,00 RUB")
	})
	t.Run("cancelled", func(t *testing.T) {
		papa, f := start(t, table)
		papa.tap("Отмена")
		free(t, papa.u.parsing.Wait, "a cancelled read still holds its dialog's work")
		dropped(t, papa, f)
	})
	t.Run("window closed", func(t *testing.T) {
		papa, f := start(t, table)
		free(t, papa.w.Close, "the window does not close until the folder answers")
		dropped(t, papa, f)
	})
	t.Run("broken off", func(t *testing.T) {
		papa, f := start(t, table)
		f.answer <- nil
		in10s(t, f.asked, "the file is not read on")
		f.answer <- errors.New("the folder is gone")
		in10s(t, f.closed, "the file stays open")
		papa.u.parsing.Wait()
		papa.want(texts(papa.screen()), "The folder is gone") // dialog.NewError capitalizes the first letter
		papa.tap("ОК")
		nothing(t, papa)
	})
	t.Run("not a table", func(t *testing.T) {
		papa, f := start(t, "PK\x03\x04\x14\x00\x06\x00")
		finish(t, papa, f)
		papa.want(texts(papa.screen()), "Этот файл не подходит")
		papa.tap("ОК")
		nothing(t, papa)
	})
	t.Run("gone before it opens", func(t *testing.T) {
		papa, _, open, path := pick(t, table)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		test.Tap(open)
		papa.want(texts(papa.screen()), "no such file")
		papa.tap("ОК")
		nothing(t, papa)
	})
	t.Run("none picked", func(t *testing.T) {
		papa, _, _, _ := pick(t, table)
		papa.tap("Отмена")
		nothing(t, papa)
	})
}
