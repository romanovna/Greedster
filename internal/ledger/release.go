package ledger

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
)

// Repository is the page of the app's source.
const Repository = "https://github.com/romanovna/Greedster"

// releasesURL is the page of the app's releases. Var so tests can point it elsewhere.
var releasesURL = Repository + "/releases"

// WatchReleases asks once a day which release of the app is the latest until ctx is done, and keeps it for NewRelease.
// Without an answer it asks again an hour later or when nudged. changed runs when it is another one than before.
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
	was, _ := h.Get("release")
	if h.Set("release", latest) == nil && h.Set("asked", today) == nil && latest != was {
		changed()
	}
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

// parseVersion reads a version like "0.3.1". Anything else is refused: it goes into a link and onto the screen.
func parseVersion(s string) ([]int, bool) {
	v := make([]int, 3)
	_, err := fmt.Sscanf(s, "%d.%d.%d", &v[0], &v[1], &v[2])
	return v, err == nil && fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) == s
}
