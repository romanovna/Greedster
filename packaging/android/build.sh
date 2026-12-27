#!/bin/sh
# Runs in the packaging/android/Dockerfile image (task package:android) and leaves the unsigned app in /work, with our classes.dex beside it for sign.sh to compare.
# It never sees the family's signing key: `fyne release` insists on one, so it gets a throwaway that ends with the container.
set -eu
version=$1 build=$2 app_id=$3
jar=$ANDROID_HOME/platforms/android-36/android.jar zxing=$ANDROID_HOME/zxing.jar
mkdir -p /tmp/app /tmp/java/classes
cd /src
cp -r go.mod go.sum cmd internal /tmp/app/

# Fyne reads these from the main package's folder. With icon layers there it compiles the manifest with aapt2, which knows attributes newer than Fyne's own table.
cp packaging/android/Icon-*.png /tmp/app/cmd/greedster/
sed "s/@VERSION@/$version/; s/@BUILD@/$build/" packaging/android/AndroidManifest.xml >/tmp/app/cmd/greedster/AndroidManifest.xml

# Fyne with fyne.patch, for the app to be built from.
go mod download fyne.io/fyne/v2 # go list alone names no folder for a module that is not there yet
cp -r "$(go list -m -f '{{.Dir}}' fyne.io/fyne/v2)" /tmp/fyne
chmod -R u+w /tmp/fyne
(cd /tmp/fyne && git apply /src/packaging/android/fyne.patch)
(cd /tmp/app && go mod edit -replace fyne.io/fyne/v2=/tmp/fyne)

# Fyne's Java activity with back.patch, and our scanner of QR codes; the fyne tool carries an older activity, already compiled.
cp /tmp/fyne/internal/driver/mobile/app/*.java /tmp/java/
cd /tmp/java
git apply /src/packaging/android/back.patch
cp /src/packaging/android/ScanActivity.java .
javac -nowarn --release 8 -cp "$jar:$zxing" -d classes ./*.java
d8 --release --min-api 29 --lib "$jar" --output /work "$zxing" $(find classes -name '*.class')

keytool -genkeypair -keystore /tmp/throwaway -storepass throwaway -alias throwaway -keyalg RSA -dname CN=throwaway
cd /tmp/app/cmd/greedster
fyne release --os android/arm64 --app-id "$app_id" --name Greedster --icon /src/packaging/Icon.png --app-version "$version" --app-build "$build" \
  --keystore /tmp/throwaway --keystore-pass throwaway --key-pass throwaway --key-name throwaway

# `fyne release` makes only a bundle for the store; bundletool turns it into an APK. HOME holds no debug key, so it stays unsigned.
mkdir -p /tmp/bundle/base/dex /tmp/bundle/base/assets
cp /work/classes.dex /tmp/bundle/base/dex/
cp /src/packaging/android/ZXING-LICENSE /tmp/bundle/base/assets/ # it asks to go with every copy
(cd /tmp/bundle && zip -q /tmp/app/cmd/greedster/Greedster.aab base/dex/classes.dex base/assets/ZXING-LICENSE)
bundletool build-apks --mode=universal --bundle=Greedster.aab --output=/tmp/greedster.apks >/tmp/log 2>&1 || { cat /tmp/log >&2; exit 1; } # otherwise it only warns that the APK is unsigned
unzip -p /tmp/greedster.apks universal.apk >/work/unsigned.apk
