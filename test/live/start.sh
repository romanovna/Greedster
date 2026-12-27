#!/bin/sh
# Starts Greedster, or the command given (task e2e-live: TestLive, which starts it), on a screen the size of its window;
# the container lives as long as that command.
set -e
mkdir -p "$HOME/.cache" # Fyne makes its cache dir there, but not the parent
if [ -d /files ]; then cp -r /files/. "$HOME"; fi # the file picker opens in $HOME
Xvfb :99 -screen 0 520x700x24 -nolisten tcp &
until xdpyinfo >/dev/null 2>&1; do sleep 0.2; done
if [ $# -eq 0 ]; then set -- /greedster; fi
exec "$@"
