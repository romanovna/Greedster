# The real app on a virtual screen: driven with xdotool for a one-off look at the window (task live),
# or synced between containers by TestLive (task e2e-live, internal/ledger/live_test.go).
# Same Go as go.mod's toolchain; Fyne's GLFW builds for X11 and Wayland, so it needs both sets of headers.
FROM golang:1.27-trixie
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        libgl1-mesa-dev libgl1-mesa-dri xorg-dev libwayland-dev libxkbcommon-dev wayland-protocols \
        xvfb x11-utils xdotool imagemagick \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY go.mod go.sum ./
COPY internal internal
COPY cmd cmd
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -buildvcs=false -o /greedster ./cmd/greedster \
    && go test -c -tags live -o /live.test ./internal/ledger/
COPY test/live/start.sh /start.sh
# xdotool types Cyrillic only in a UTF-8 locale; Mesa draws in software.
ENV DISPLAY=:99 LANG=C.UTF-8 LIBGL_ALWAYS_SOFTWARE=1
ENTRYPOINT ["/start.sh"]
