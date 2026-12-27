// Greedster: family income and expenses that sync between devices on the home network, no server.
package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"greedster/internal/ledger"
	"greedster/internal/ui"
)

func main() {
	a := app.NewWithID("io.greedster.app")
	a.Settings().SetTheme(ui.Theme{})
	w := a.NewWindow("Greedster")
	w.Resize(fyne.NewSize(520, 700))

	home, err := ledger.OpenHome(a.Storage().RootURI().Path())
	if err != nil {
		ui.OpenFailed(w, err)
		w.ShowAndRun()
		return
	}
	defer home.Close()

	stop := ui.Show(w, home)
	a.Run()
	stop() // closing the window or a signal ran it already; a quit from the system menu did not
}
