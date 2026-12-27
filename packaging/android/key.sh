#!/bin/sh
# Runs in the packaging/android/Dockerfile image without network (task package:android:key): makes the family's signing key and writes down its fingerprint.
# keytool asks for the password itself; nothing here reads or stores it. A key that is there already only gets its fingerprint back.
set -eu
umask 077
key=/keys/android.keystore
if [ ! -s "$key" ]; then
  # 30 years: Android asks for at least 25. The name goes into every APK, so it names no person.
  # The certificate, public in every APK anyway, stays readable without the password for the fingerprint below.
  keytool -J-Dkeystore.pkcs12.certProtectionAlgorithm=NONE -genkeypair -keystore /tmp/key -alias greedster -keyalg RSA -keysize 4096 -validity 10950 -dname CN=Greedster
  cp /tmp/key "$key"
fi
keytool -exportcert -keystore "$key" -alias greedster </dev/null >/tmp/cert 2>/tmp/log || { cat /tmp/cert /tmp/log >&2; exit 1; }
sha256sum /tmp/cert | cut -d ' ' -f 1 >/print/key.sha256
