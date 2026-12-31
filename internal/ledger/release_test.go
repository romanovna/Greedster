package ledger

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestNewRelease: only a whole version above the app's own, and only from a link that leads to a release, is a new one.
// The day's question is asked until it is answered, then not again.
func TestNewRelease(t *testing.T) {
	defer func(r, n string) { releasesURL, newsURL = r, n }(releasesURL, newsURL)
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
		releasesURL, newsURL = srv.URL, srv.URL+"/raw/v"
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

// TestNews: the news of a release come with it, in both languages. They never hold it up nor outlive it: a release whose
// news are missing or broken is told of without any, and its news are asked for again the next day.
func TestNews(t *testing.T) {
	defer func(r, n string) { releasesURL, newsURL = r, n }(releasesURL, newsURL)
	h, err := OpenHome(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	tag, body, told := "", "", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest":
			http.Redirect(w, r, "/tag/v"+tag, http.StatusFound)
		case r.URL.Path == "/raw/v"+tag+"/packaging/news.json" && body != "":
			_, _ = w.Write([]byte(body))
		case !strings.HasPrefix(r.URL.Path, "/tag/"):
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	releasesURL, newsURL = srv.URL, srv.URL+"/raw/v"
	for _, c := range []struct {
		name, tag, body, ru, en string
		told                    int
	}{
		{"with news", "0.8.0", `{"version": "0.8.0", "ru": " цель\nнакоплений ", "en": "a savings goal"}`, "цель накоплений", "a savings goal", 1},
		{"the next day, news kept", "0.8.0", "", "цель накоплений", "a savings goal", 1},
		{"another release, no news", "0.9.0", "", "", "", 2},
		{"broken news", "0.9.0", `{"ru": "лим`, "", "", 2},
		{"news a day late", "0.9.0", `{"ru": "лимиты"}`, "лимиты", "", 3},
		{"news too long for a card", "0.10.0", `{"ru": "` + strings.Repeat("я", newsLimit+1) + `", "en": "` + strings.Repeat("я", newsLimit) + `"}`, "", strings.Repeat("я", newsLimit), 4},
		{"a page instead of news", "0.11.0", "<html>" + strings.Repeat(" ", 1<<20), "", "", 5},
	} {
		tag, body = c.tag, c.body
		if err := h.Set("asked", ""); err != nil {
			t.Fatal(err)
		}
		h.askRelease(t.Context(), func() { told++ })
		if v, ru, en := h.NewRelease("0.7.0"), h.News("ru"), h.News("en"); v != c.tag || ru != c.ru || en != c.en || told != c.told {
			t.Errorf("%s: version %q, news %q and %q, told %d times; want %q, %q, %q, %d", c.name, v, ru, en, told, c.tag, c.ru, c.en, c.told)
		}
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
	if want := "https://github.com/romanovna/Greedster/raw/v"; newsURL != want {
		t.Errorf("the news of a release are asked at %s, want %s", newsURL, want)
	}
}
