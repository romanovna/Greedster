#!/bin/sh
# Runs in the packaging/android/Dockerfile image without network, the only step that sees the family's key (/key): signs /work/unsigned.apk and checks the result.
# Only an APK that passes every check gets into /out. apksigner asks for the password itself, or reads one line of stdin.
set -eu
version=$1 build=$2 app_id=$3
out=/out/Greedster-$version-android-arm64.apk
apk=/work/signed.apk
fail() { echo "apk: $1" >&2; exit 1; }

apksigner sign --ks /key --out "$apk" /work/unsigned.apk 2>/tmp/log || { grep '^Caused by' /tmp/log || cat /tmp/log; fail "not signed, is the password right?"; } >&2

# An APK under another key does not install over the family's app, and uninstalling that one deletes its entries.
apksigner verify --verbose --print-certs "$apk" >/tmp/signature
grep -q '^Verified using v[23] scheme.*: true' /tmp/signature || fail "no v2 or v3 signature, Android 11 and later refuse it"
grep -q "certificate SHA-256 digest: $(cat /key.sha256)\$" /tmp/signature || fail "signed by a key other than the one pinned in packaging/android/key.sha256"

aapt2 dump badging "$apk" >/tmp/badging
grep -q "^package: name='$app_id' versionCode='$build' versionName='$version'" /tmp/badging || fail "the package name is not ANDROID_ID of packaging/Taskfile.yml, or the version or build is not the one in FyneApp.toml"
grep -q "^targetSdkVersion:'36'" /tmp/badging || fail "targetSdk is not 36"
grep -q "^minSdkVersion:'29'" /tmp/badging || fail "minSdk is not 29, and before Android 10 uninstalling deletes the entries without asking"
! grep -q debuggable /tmp/badging || fail "it is debuggable, so anyone with a cable reads the entries"

aapt2 dump xmltree --file AndroidManifest.xml "$apk" >/tmp/manifest
grep -q ':allowBackup(.*=false$' /tmp/manifest || fail "Android would copy the family code to Google's cloud"
grep -q ':hasFragileUserData(.*=true$' /tmp/manifest || fail "uninstalling it would delete the entries without asking"

unzip -p "$apk" classes.dex | cmp - /work/classes.dex || fail "Fyne's Java code without back.patch: Back breaks and typed amounts get lost"

# Phones with 16 KB memory pages: the archive, then the segments of each library and the end of RELRO in ours, which zipalign does not see.
# RELRO of ONNX Runtime ends off a page, but fills a segment of its own: nothing the library writes to later shares that page.
zipalign -c -P 16 4 "$apk" || fail "the archive is not aligned to 16 KB"
unzip -qj "$apk" 'lib/*' -d /tmp/lib
for lib in libGreedster.so libonnxruntime.so; do [ -s /tmp/lib/$lib ] || fail "$lib is missing"; done
for lib in /tmp/lib/*; do
  readelf -lW "$lib" >/tmp/segments
  grep -q LOAD /tmp/segments || fail "${lib##*/} has no segments to check"
  ! grep LOAD /tmp/segments | grep -qv '0x4000$' || fail "a segment of ${lib##*/} is not aligned to 16 KB"
done
read -r _ _ address _ _ size _ <<END
$(readelf -lW /tmp/lib/libGreedster.so | grep GNU_RELRO)
END
[ $(((address + size) % 16384)) = 0 ] || fail "RELRO of libGreedster.so does not end on a 16 KB page"

[ "$(unzip -Z1 "$apk" 'assets/receipt/*' | wc -l)" = 5 ] || fail "some of the networks that read receipts, or of their letters, are missing"
! grep -q telemetry_1ds /tmp/lib/libonnxruntime.so || fail "this ONNX Runtime reports to Microsoft, and nothing of a family's leaves its devices"

cp "$apk" "$out.partial"
mv "$out.partial" "$out" # an interrupted copy never looks finished
echo "Signed and checked: dist/${out#/out/}"
