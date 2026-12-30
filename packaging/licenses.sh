#!/bin/sh
# Prints the license of the app and of everything in it that others wrote, for internal/ui/licenses.txt (task licenses), which the app shows.
# Most of them ask for their text in every copy. task lint compares, so a new or updated module does not reach a release without its own.
set -eu
export LC_ALL=C CGO_ENABLED=1
cd "$(dirname "$0")/.."

section() { # a name and its text; no text starts a line with "=== " itself
  [ -n "$2" ] || { echo "licenses: no license text for $1" >&2; exit 1; } # also when the command that reads it failed
  printf '\n=== %s\n\n%s\n' "$1" "$2" | tr -d '\r\f' | expand | sed 's/ *$//'
}

section Greedster "$(cat LICENSE)"
section Nunito "$(cat internal/ui/fonts/OFL.txt)"
section 'Phosphor Icons' "$(cat internal/ui/icons/LICENSE)"
# What comes from the images of packaging/Taskfile.yml and packaging/android/Dockerfile: what reads QR codes and print on Android, and the runtimes that zig cc puts into the desktop builds.
for file in packaging/licenses/*; do section "${file##*/}" "$(cat "$file")"; done

modules=$(
  for target in linux/amd64 windows/amd64 android/arm64; do
    GOOS=${target%/*} GOARCH=${target#*/} go list -tags release -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/greedster || exit
  done
)
section Go "$(cat "$(go list -m -f '{{.Dir}}' golang.org/x/net)/LICENSE")" # the same text as Go's own, which not every install keeps in GOROOT

# GLFW holds this code with its licenses only in the comments on top.
section 'Wayland protocols' "$(
  for file in "$(go list -m -f '{{.Dir}}' github.com/go-gl/glfw/v3.4/glfw)"/glfw/include/*-client-protocol-code.h; do
    awk '/^\/\*$/ { on = 1; next } on && /^ \*\// { exit } on { sub(/^ \* ?/, ""); print } END { print "" }' "$file"
  done
)"

echo "$modules" | sort -u | while read -r module dir; do
  section "$module" "$(
    find "$dir" -type f \( -iname 'licen[sc]e*' -o -iname 'copying*' -o -iname 'notice*' \) ! -name '*.go' ! -path "$dir/cmd/*" ! -path '*/testdata/*' | sort |
      while read -r file; do cat "$file"; echo; done
  )"
done
