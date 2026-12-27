package ledger

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestNewRelease: only a whole version above the app's own, and only from a link that leads to a release, is a new one.
// The day's question is asked until it is answered, then not again.
func TestNewRelease(t *testing.T) {
	defer func(u string) { releasesURL = u }(releasesURL)
	for _, c := range []struct{ tag, mine, want string }{
		{"v0.3.2", "0.3.1", "0.3.2"},
		{"v0.10.0", "0.9.9", "0.10.0"},
		{"v1.0.0", "0.9.9", "1.0.0"},
		{"v0.3.1", "0.3.1", ""},
		{"v0.3.1", "0.4.0", ""}, // built before its release is out
		{"v0.3.2", "", ""},
		{"0.3.2", "0.3.1", ""},
		{"v0.3.2-rc1", "0.3.1", ""},
		{"v0.3.2/more", "0.3.1", ""},
		{"v0.3", "0.3.1", ""},
		{"", "0.3.1", ""}, // no release yet, or a Wi-Fi's own page to log in
	} {
		h, err := OpenHome(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		down, asked, told := true, 0, 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case down:
				http.Error(w, "down", http.StatusBadGateway)
			case r.URL.Path == "/latest" && c.tag != "":
				asked++
				http.Redirect(w, r, "/tag/"+c.tag, http.StatusFound)
			}
		}))
		releasesURL = srv.URL
		ask := func() { h.askRelease(t.Context(), func() { told++ }) }
		ask()
		if got := h.NewRelease(c.mine); got != "" || told > 0 {
			t.Errorf("%q over %q: a new version %q from a page that is down", c.tag, c.mine, got)
		}
		down = false
		ask()
		if got := h.NewRelease(c.mine); got != c.want {
			t.Errorf("%q over %q: the new version is %q, want %q", c.tag, c.mine, got, c.want)
		}
		if c.want != "" {
			ask()
			if asked != 1 || told != 1 {
				t.Errorf("%q: asked %d times and told %d times in a day, want once", c.tag, asked, told)
			}
		}
		srv.Close()
		h.Close()
	}
}

// TestReleaseFile: every app released so far has these links in it. Never edit the test to pass: a release whose tag or
// files are named otherwise cannot be downloaded from them.
func TestReleaseFile(t *testing.T) {
	const page = "https://github.com/romanovna/Greedster/releases/"
	for _, c := range []struct{ goos, goarch, want string }{
		{"android", "arm64", page + "download/v0.4.0/Greedster-0.4.0-android-arm64.apk"},
		{"linux", "amd64", page + "download/v0.4.0/Greedster-0.4.0-linux-amd64.tar.xz"},
		{"windows", "amd64", page + "download/v0.4.0/Greedster-0.4.0-windows-amd64.msi"},
		{"linux", "arm64", page + "tag/v0.4.0"}, // built by hand
	} {
		if got := ReleaseFile("0.4.0", c.goos, c.goarch); got != c.want {
			t.Errorf("%s-%s downloads %s, want %s", c.goos, c.goarch, got, c.want)
		}
	}
}
