package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Repository is the page of the app's source.
const Repository = "https://github.com/romanovna/Greedster"

// releasesURL is the page of the app's releases. Var so tests can point it elsewhere.
var releasesURL = Repository + "/releases"

// newsURL and a version lead to the repository as released. Var so tests can point it elsewhere.
var newsURL = Repository + "/raw/v"

// newsLimit is how many letters one piece of news may have: two lines of a card over the entries on a phone.
const newsLimit = 80

// WatchReleases asks once a day which release of the app is the latest until ctx is done, and keeps it for NewRelease.
// Without an answer it asks again an hour later or when nudged. changed runs when it is another one than before or
// its news came.
func (h *Home) WatchReleases(ctx context.Context, now *Nudge, changed func()) {
	every(ctx, time.Hour, now, func() { h.askRelease(ctx, changed) })
}

func (h *Home) askRelease(ctx context.Context, changed func()) {
	today := time.Now().Format(time.DateOnly)
	if asked, _ := h.Get("asked"); asked == today {
		return
	}
	latest, err := latestRelease(ctx)
	if err != nil {
		return // offline, most likely, and nothing the family waits for
	}
	if was, _ := h.Get("release"); latest != was {
		// Told before its news come, which may take long or fail. The old ones go first: none stand under another release.
		if h.Set("news", "") != nil || h.Set("release", latest) != nil {
			return
		}
		changed()
	}
	if had, _ := h.Get("news"); had == "" {
		news := releaseNews(ctx, latest)
		if news == "" && ctx.Err() != nil {
			return // the app closes, and its next start asks again
		}
		if news != "" && h.Set("news", news) == nil {
			changed()
		}
	}
	_ = h.Set("asked", today) // on error it asks again in an hour
}

// ReleaseNews is what one release brought, the main thing first.
type ReleaseNews struct {
	Version string
	News    []string
}

// News says in a language ("ru", "en") what the releases after version brought, the newest first, as far as the latest
// one that WatchReleases heard of tells.
func (h *Home) News(version, language string) (news []ReleaseNews) {
	kept, _ := h.Get("news")
	var all map[string]map[string][]string
	_ = json.Unmarshal([]byte(kept), &all) // what reads so, whatever else a later version puts there
	mine, _ := parseVersion(version)
	for v, said := range all {
		r := ReleaseNews{Version: v}
		for _, n := range said[language] {
			if n = strings.Join(strings.Fields(n), " "); n != "" && utf8.RuneCountInString(n) <= newsLimit {
				r.News = append(r.News, n)
			}
		}
		if theirs, ok := parseVersion(v); ok && slices.Compare(theirs, mine) > 0 && len(r.News) > 0 {
			news = append(news, r)
		}
	}
	slices.SortFunc(news, func(a, b ReleaseNews) int {
		va, _ := parseVersion(a.Version)
		vb, _ := parseVersion(b.Version)
		return slices.Compare(vb, va)
	})
	return news
}

// NewRelease is the latest release WatchReleases heard of, like "0.4.0", if it is newer than version, the app's own;
// else it is empty.
func (h *Home) NewRelease(version string) string {
	latest, _ := h.Get("release")
	mine, ok := parseVersion(version)
	if theirs, heard := parseVersion(latest); ok && heard && slices.Compare(theirs, mine) > 0 {
		return latest
	}
	return ""
}

// ReleaseFile is the link to the file of a release for a system, or to the release itself if it has none for it.
func ReleaseFile(version, goos, goarch string) string {
	system := goos + "-" + goarch
	ext, ok := map[string]string{"android-arm64": ".apk", "linux-amd64": ".tar.xz", "windows-amd64": ".msi"}[system]
	if !ok {
		return releasesURL + "/tag/v" + version
	}
	return releasesURL + "/download/v" + version + "/Greedster-" + version + "-" + system + ext
}

// latestRelease asks GitHub, whose link to the latest release leads to its tag. Its API answers one address 60 times an
// hour, and all the phones of a mobile network may share one.
func latestRelease(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, releasesURL+"/latest", nil)
	if err != nil {
		return "", err
	}
	resp, err := webClient.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	tag := path.Base(resp.Request.URL.Path)
	version := strings.TrimPrefix(tag, "v")
	if _, ok := parseVersion(version); !ok || version == tag || resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("latest release: %s at %s", resp.Status, resp.Request.URL)
	}
	return version, nil
}

// releaseNews asks for packaging/news.json as it was in the release of version. It is empty without an answer that
// News can read.
func releaseNews(ctx context.Context, version string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, newsURL+version+"/packaging/news.json", nil)
	if err != nil {
		return ""
	}
	resp, err := webClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // it holds the news of every version, and only grows
	if err != nil || resp.StatusCode != http.StatusOK || json.Unmarshal(body, &map[string]any{}) != nil {
		return ""
	}
	return string(body)
}

// parseVersion reads a version like "0.3.1". Anything else is refused: it goes into a link and onto the screen.
func parseVersion(s string) ([]int, bool) {
	v := make([]int, 3)
	_, err := fmt.Sscanf(s, "%d.%d.%d", &v[0], &v[1], &v[2])
	return v, err == nil && fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) == s
}
