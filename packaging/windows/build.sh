#!/bin/sh
# Runs in the packaging/windows/Dockerfile image (task package:windows) and turns fyne-cross's Greedster.exe into /out/Greedster-<version>-windows-amd64.msi.
set -eu
version=$1 build=$2 app_id=$3
out=/out/Greedster-$version-windows-amd64.msi
cd "$(mktemp -d)"
unzip -q /src/fyne-cross/dist/windows-amd64/Greedster.exe.zip
magick /src/packaging/Icon.png -define icon:auto-resize=256,48,32,16 Greedster.ico
wixl -a x64 -D Version="$version" -D FileVersion="$version.$build" -D AppID="$app_id" -D Exe=Greedster.exe -D Icon=Greedster.ico -o "$out" /src/packaging/windows/greedster.wxs
# The old version's uninstall deletes the firewall rules, so it must end before this version adds them (1510).
# wixl picks RemoveExistingProducts' sequence number, so this line checks it.
msiinfo export "$out" InstallExecuteSequence | awk -F'\t' '$1 == "RemoveExistingProducts" && $3 + 0 < 1500 { ok = 1 } END { exit !ok }' ||
  { echo "msi: RemoveExistingProducts is missing or not before InstallInitialize (1500)" >&2; rm -f "$out"; exit 1; }
