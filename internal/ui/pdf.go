package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

// parsePDF reads a statement; end-to-end tests swap it to hold a parse open.
var parsePDF = importer.ParsePDF

// importPDF reads a bank statement off the UI goroutine behind a progress dialog, so a long one does not freeze
// the window. A locked one asks for its password and comes back here with it.
func (u *ui) importPDF(data []byte, password string) {
	name, _ := u.store.Get("name")
	u.behindProgress(tr("Читаю выписку…"), func() func() {
		st, err := parsePDF(data, password, name)
		return func() {
			if errors.Is(err, importer.ErrPassword) {
				u.askPassword(data, password != "")
				return
			}
			if err != nil {
				u.showError(importError(err))
				return
			}
			if err := u.offerStatement(st); err != nil {
				u.showError(importError(err))
			}
		}
	})
}

// behindProgress runs work off the UI goroutine behind an endless progress dialog and calls the function it
// returns on the UI goroutine, unless the window is closing.
func (u *ui) behindProgress(title string, work func() (then func())) {
	bar := widget.NewProgressBarInfinite()
	progress := dialog.NewCustomWithoutButtons(title, bar, u.w)
	u.showDialog(progress, nil)
	u.behind(u.ctx, bar, progress, work)
}

// behindCancel is behindProgress with a Cancel button: it ends the context work runs under, as closing the window
// does, and drops the function work returns.
func (u *ui) behindCancel(title string, work func(ctx context.Context) (then func())) {
	ctx, cancel := context.WithCancel(u.ctx)
	bar := widget.NewProgressBarInfinite()
	progress := dialog.NewCustom(title, tr("Отмена"), bar, u.w)
	progress.SetOnClosed(cancel)
	u.openDialog(progress)
	u.behind(ctx, bar, progress, func() func() { return work(ctx) })
}

func (u *ui) behind(ctx context.Context, bar *widget.ProgressBarInfinite, progress dialog.Dialog, work func() (then func())) {
	u.parsing.Go(func() {
		then := work()
		fyne.Do(func() {
			dropped := ctx.Err() != nil // before Hide: hiding a dialog with a Cancel button cancels ctx
			bar.Stop()                  // the hidden dialog keeps its bar animating otherwise
			progress.Hide()
			if dropped {
				return // cancelled, or the window is closing: no dialogs on the way out
			}
			then()
		})
	})
}

// offerStatement asks before importing a statement. Payments within the family are left out (see importer.Kin).
// Ones imported before the family's other account was known are deleted, as the question says. Entries typed by hand
// are never deleted; those the statement has take its amount.
func (u *ui) offerStatement(st importer.Statement) error {
	var k importer.Kin
	var err error
	if k.Accounts, err = u.store.Kin("accounts"); err != nil {
		return err
	}
	if k.Transfers, err = u.store.Kin("transfers"); err != nil {
		return err
	}
	if st.Holder != "" && st.Account != "" {
		k.Accounts[st.Account] = st.Holder
	}
	have, err := u.store.Entries()
	if err != nil {
		return err
	}
	// Only statement entries join the family check: a hand-typed note can name a holder without being a transfer,
	// and a spare row beats a lost entry.
	all, here := []ledger.Entry{}, map[string]bool{}
	for _, h := range have {
		h.ID = h.PaymentID()
		here[h.ID] = true
		if h.Checked == "import" || h.ID == h.StatementID() { // the second came back from a CSV file
			all = append(all, h)
		}
	}
	for _, e := range st.Entries {
		if !here[e.ID] {
			all = append(all, e)
		}
	}
	ids, seen := k.Within(all)
	es := slices.DeleteFunc(slices.Clone(st.Entries), func(e ledger.Entry) bool { return ids[e.ID] })
	var stale []string
	have = slices.DeleteFunc(have, func(e ledger.Entry) bool {
		within := ids[e.PaymentID()]
		if within {
			stale = append(stale, e.ID)
		}
		return within
	})
	known, err := u.store.Seen(es)
	if err != nil {
		return err
	}
	auto, err := u.store.AutoFiled()
	if err != nil {
		return err
	}
	// A version that did not keep the bank's note lost it where a person wrote over it, as a CSV file does: this statement
	// has it again. An ID that is in it can only be of that payment.
	printed := map[string]string{}
	for _, e := range st.Entries {
		printed[e.ID] = e.Note
	}
	lost := map[string]string{}
	for i, h := range have {
		if note := printed[h.PaymentID()]; h.Bank == "" && note != "" && note != h.Note {
			have[i].Bank, lost[h.ID] = note, note
		}
		if h.Matched() {
			have[i].Bank = "" // this statement may match more of them: once it is in, fileImported goes by them all
		}
	}
	es = importer.WithCategories(es, importer.AsPrinted(have), auto, shopHome)
	found := importer.Check(es, have, known)
	corrected := 0
	for _, m := range found.Matches {
		if m.Typed.Amount != m.Stated.Amount {
			corrected++
		}
	}
	question := fmt.Sprintf(tr("Операций в выписке: %d, новых: %d."), len(st.Entries), len(found.Fresh))
	for _, l := range []struct {
		text string
		n    int
	}{
		{tr("Загружены раньше: %d."), len(es) - len(found.Fresh) - len(found.Matches)},
		{tr("Сверено с внесёнными вручную: %d."), len(found.Matches)},
		{tr("Из них сумма станет как в выписке: %d."), corrected},
		{tr("Переводы внутри семьи, не загружаются: %d."), len(st.Entries) - len(es)},
		{tr("Уже загруженные переводы внутри семьи будут удалены: %d."), len(stale)},
		{tr("Возможно, внесены дважды: %d."), found.Twice},
		{tr("Внесены вручную, в выписке не найдены: %d."), found.Alone},
	} {
		if l.n > 0 {
			question += "\n" + fmt.Sprintf(l.text, l.n)
		}
	}
	u.confirmImport(found.Fresh, len(es), question+"\n\n"+tr("Загрузить?"), func() (int, error) {
		added, err := u.store.ImportStatement(found.Fresh, found.Matches)
		if err != nil {
			return 0, err
		}
		errs := []error{u.store.AddKin("transfers", seen), u.store.KeepNotes(lost)}
		if st.Holder != "" && st.Account != "" {
			errs = append(errs, u.store.AddKin("accounts", map[string]string{st.Account: st.Holder}))
		}
		for _, id := range stale {
			errs = append(errs, u.store.Delete(id))
		}
		errs = append(errs, fileImported(u.store))
		return added, errors.Join(errs...)
	})
	return nil
}

// askPassword asks for a statement's password; nothing keeps it beyond this form and one parse.
func (u *ui) askPassword(data []byte, wrong bool) {
	pw := newPasswordEntry()
	item := widget.NewFormItem(tr("Пароль"), pw)
	if wrong {
		item.HintText = tr("Неверный пароль")
	}
	u.showForm(tr("Выписка защищена паролем"), tr("Открыть"), tr("Отмена"), nil, []*widget.FormItem{item}, func() error {
		u.importPDF(data, pw.Text)
		return nil
	})
}

// refiled returns those of the statement entries which picks that belong elsewhere by what the family has chosen by now
// (importer.WithCategories), each with its new category. Entries a person chose a category for are never among them.
func refiled(s *ledger.Store, which func(e ledger.Entry, by ledger.Filed) bool) ([]ledger.Entry, error) {
	have, auto, err := filed(s)
	if err != nil {
		return nil, err
	}
	es := slices.DeleteFunc(slices.Clone(have), func(e ledger.Entry) bool { return auto[e.ID] == 0 || !which(e, auto[e.ID]) })
	return changed(es, importer.WithCategories(es, have, auto, shopHome)), nil
}

// filed returns all entries, each with the bank's note if one names the other side, and which of them the app filed itself.
func filed(s *ledger.Store) (have []ledger.Entry, auto map[string]ledger.Filed, err error) {
	if have, err = s.Entries(); err != nil {
		return nil, nil, err
	}
	auto, err = s.AutoFiled()
	return importer.AsPrinted(have), auto, err
}

// changed returns those of now whose category is not the one the same entry had in was.
func changed(was, now []ledger.Entry) (out []ledger.Entry) {
	for i, e := range now {
		if e.Category != was[i].Category {
			out = append(out, e)
		}
	}
	return out
}

// fileLeft moves the family's own categories that are presets by now into those (ownPresets), then out of "Прочее" what
// belongs elsewhere by now, after a backup, and returns how many entries: a newer version has more presets and
// knows more shops, and an older one on another device leaves its imports there. It takes nothing out of any other
// category, or two versions that disagree would move an entry to and fro at every start, nor what the app has put there
// itself as choices disagreed: that waits for the next one.
func fileLeft(s *ledger.Store) (int, error) {
	own, err := ownPresets(s)
	if err != nil {
		return 0, err
	}
	if es, err := refiled(s, unfiled); err != nil || len(own)+len(es) == 0 {
		return 0, err
	}
	if err := s.Backup(); err != nil {
		return 0, err
	}
	n, err := joinPresets(s, own)
	if err != nil {
		return n, err
	}
	es, err := refiled(s, unfiled) // anew: a backup takes a while, and an edit meanwhile may tell otherwise
	if err != nil {
		return n, err
	}
	m, err := s.FileImported(es)
	return n + m, err
}

// A kindCategory is a category of one kind, as stored.
type kindCategory struct{ kind, category string }

// ownPresets returns the categories in use that name a preset in other letters or in English: the family made them before
// a version brought the preset, and the form offers the two side by side.
func ownPresets(s *ledger.Store) (own []kindCategory, err error) {
	for _, kind := range []string{ledger.Expense, ledger.Income} {
		used, err := s.Categories(kind)
		if err != nil {
			return nil, err
		}
		for _, c := range used {
			if isPreset(categoryKey(c, nil)) && !isPreset(c) {
				own = append(own, kindCategory{kind, c})
			}
		}
	}
	return own, nil
}

// joinPresets moves the entries of own into the presets and returns how many. Those the app filed stay its own choice, so
// they go on following the family's: a rename alone would make them a person's.
func joinPresets(s *ledger.Store, own []kindCategory) (n int, err error) {
	have, auto, err := filed(s)
	if err != nil {
		return 0, err
	}
	var es []ledger.Entry
	for _, e := range have {
		if auto[e.ID] != 0 && slices.Contains(own, kindCategory{e.Kind, e.Category}) {
			e.Category = categoryKey(e.Category, nil)
			es = append(es, e)
		}
	}
	if n, err = s.FileImported(es); err != nil {
		return 0, err
	}
	for _, c := range own {
		m, err := s.RenameCategory(c.kind, c.category, categoryKey(c.category, nil))
		if err != nil {
			return n, err
		}
		n += m
	}
	return n, nil
}

func unfiled(e ledger.Entry, by ledger.Filed) bool {
	return e.Category == other && by == ledger.AsImported
}

// fileImported works out transfers to people anew once a statement came in, as one may show that a person pays back, and
// what is left in "Прочее", as one may bring back a bank's note that a person had written over or confirm typed entries.
func fileImported(s *ledger.Store) error {
	es, err := refiled(s, func(e ledger.Entry, by ledger.Filed) bool {
		_, person, _ := importer.OtherSide(e.Note)
		return person != "" || unfiled(e, by)
	})
	if err != nil {
		return err
	}
	_, err = s.FileImported(es)
	return err
}

// saveEdit saves e as the form changed it from was. If its category did, the statement entries of its shop or person that
// nobody chose one for move as the family's choices tell by now; moved is how many: a first statement brings a year of them.
func saveEdit(s *ledger.Store, was, e ledger.Entry) (moved int, err error) {
	if e.Category == was.Category {
		return 0, s.Update(was, e)
	}
	auto, err := s.AutoFiled()
	if err != nil {
		return 0, err
	}
	own := auto[e.ID] == 0
	if err := s.Update(was, e); err != nil {
		return 0, err
	}
	have, auto, err := filed(s)
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(have, func(h ledger.Entry) bool { return h.ID == e.ID })
	if i < 0 { // deleted on another device while the form was open
		return 0, nil
	}
	_, _, key := importer.OtherSide(have[i].Note)
	var es []ledger.Entry
	var at []int    // where in have
	backed := false // another choice still holds those that went by this one, or may
	for i, h := range have {
		shop, person, k := importer.OtherSide(h.Note)
		named := shop != "" || person != ""
		switch {
		case h.ID == e.ID || h.Kind != e.Kind:
		case k != key:
			// A version that did not keep the bank's note may have lost it: that payment may be this shop's too.
			reworded := auto[h.ID] == 0 && h.Checked == "import" && h.Bank == "" && !named && !h.NoteAsRead()
			backed = backed || reworded && (h.Category == was.Category || was.Category == other)
		case auto[h.ID] == 0:
			backed = backed || h.Category == was.Category
		case named: // cash and transfers that name nobody share a key by chance
			es, at = append(es, h), append(at, i)
		}
	}
	home := func(h ledger.Entry) string { // what a chain left behind as it got a newer preset stays, unless the family picks that one
		at := shopHome(h)
		if was, moved := cameFrom[at]; moved && h.Category == was {
			return was
		}
		return at
	}
	follow := slices.Clone(es)
	for i, h := range es {
		switch {
		case shopHome(h) == e.Category && cameFrom[e.Category] == was.Category && h.Category == was.Category: // one ride filed as a taxi takes the old ones along, of any amount
			follow[i].Category, have[at[i]].Category = e.Category, e.Category
		case !own || backed || h.Category != was.Category || shopHome(h) != "":
		case was.Category == other: // the shop is taken up anew
			auto[h.ID] = ledger.AsImported
		default: // the only choice they went by was changed: they go along
			follow[i].Category, have[at[i]].Category = e.Category, e.Category
		}
	}
	return s.FileImported(changed(es, importer.WithCategories(follow, have, auto, home)))
}
