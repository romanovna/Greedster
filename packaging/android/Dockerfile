# Builds, signs and checks the Android APK (task package:android): the fyne-cross image plus what it lacks.
# Its own zipalign misses libc++.so, so `fyne release` fails; android.jar of API 36 is for our manifest and Fyne's Java code; zxing.jar reads QR codes in ScanActivity.java; readelf is for sign.sh.
# Pinned by digest and checksum like the images in packaging/Taskfile.yml, because the APK is a release artifact. For a new zxing.jar check packaging/licenses/ZXing.
FROM fyneio/fyne-cross-images@sha256:8293173ef4b30568a0ce1690ec9948b99fbf72cf385960d29f0e8d7d25d32e8c
RUN apt-get update && apt-get install -y --no-install-recommends binutils && rm -rf /var/lib/apt/lists/*
ENV BUILD_TOOLS=$ANDROID_HOME/build-tools/36.1.0
RUN set -eux; cd /tmp; R=https://dl.google.com/android/repository; \
    curl -fsSLO $R/build-tools_r36.1_linux.zip; curl -fsSLO $R/platform-36_r02.zip; \
    curl -fsSL -o bundletool.jar https://github.com/google/bundletool/releases/download/1.18.3/bundletool-all-1.18.3.jar; \
    curl -fsSL -o zxing.jar https://repo1.maven.org/maven2/com/google/zxing/core/3.5.4/core-3.5.4.jar; \
    echo "936a0d6bd5ae3e2118a7567dddbc95ff67ed46e9  build-tools_r36.1_linux.zip" | sha1sum -c; \
    echo "2c1a80dd4d9f7d0e6dd336ec603d9b5c55a6f576  platform-36_r02.zip" | sha1sum -c; \
    echo "a099cfa1543f55593bc2ed16a70a7c67fe54b1747bb7301f37fdfd6d91028e29  bundletool.jar" | sha256sum -c; \
    echo "71de5d89341b5fcf5dd89da7f44e84d825d0e084cdf3ec77c9abe26b0f0ceb13  zxing.jar" | sha256sum -c; \
    unzip -q build-tools_r36.1_linux.zip -d bt; unzip -q platform-36_r02.zip -d pl; \
    rm -rf $ANDROID_HOME/build-tools/*; mkdir -p $ANDROID_HOME/platforms; \
    mv bt/* $BUILD_TOOLS; mv pl/* $ANDROID_HOME/platforms/android-36; \
    mv bundletool.jar zxing.jar $ANDROID_HOME/; rm -r bt pl *.zip; chmod -R a+rX $ANDROID_HOME
ENV PATH=$BUILD_TOOLS:$PATH
