# Builds, signs and checks the Android APK (task package:android): the fyne-cross image plus what it lacks.
# Its own zipalign misses libc++.so, so `fyne release` fails; android.jar of API 36 is for our manifest and Fyne's Java code; zxing.jar reads QR codes in ScanActivity.java; ONNX Runtime with the networks of PaddleOCR (receipt/) reads print in cmd/greedster/reader_android.go; readelf is for sign.sh.
# Pinned by digest and checksum like the images in packaging/Taskfile.yml, because the APK is a release artifact. For a new zxing.jar, ONNX Runtime or networks check their files in packaging/licenses/.
# ONNX Runtime stays at 1.22.0: 1.32.0 carries Microsoft's telemetry, and sign.sh refuses it.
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
    curl -fsSL -o onnxruntime.zip https://repo1.maven.org/maven2/com/microsoft/onnxruntime/onnxruntime-android/1.22.0/onnxruntime-android-1.22.0.aar; \
    N=https://huggingface.co/monkt/paddleocr-onnx/resolve/7b02d0a30a07ba2b92ad1ff5a8941ae2c633de65; mkdir receipt; \
    curl -fsSL -o receipt/find.onnx $N/detection/v3/det.onnx; \
    curl -fsSL -o receipt/cyrillic.onnx $N/languages/eslav/rec.onnx; curl -fsSL -o receipt/cyrillic.txt $N/languages/eslav/dict.txt; \
    curl -fsSL -o receipt/thai.onnx $N/languages/thai/rec.onnx; curl -fsSL -o receipt/thai.txt $N/languages/thai/dict.txt; \
    echo "04a4617a9c797cf49225595e45b5546081cb34c86ac817581141577d3b7dbfe2  onnxruntime.zip" | sha256sum -c; \
    echo "ee40e80071ba3a320d4efda75f3e22047a7d049e9bf7bcaaf9daea23fc21b935  receipt/find.onnx" | sha256sum -c; \
    echo "dc6bf0e855247decce214ba6dae5bc135fa0ad725a5918a7fcfb59fad6c9cdee  receipt/cyrillic.onnx" | sha256sum -c; \
    echo "2b6e56b1872200349e227574c25aeb0e0f9af9b8356e9ff5f75ac543a535669a  receipt/thai.onnx" | sha256sum -c; \
    echo "3e95f1581557162870cacdba5af91a4c6be2890710d395b0c3c7578e7ee5e6eb  receipt/cyrillic.txt" | sha256sum -c; \
    echo "57f5406f94bb6688fb7077f7be65f08bbd71cecf48c01ea26c522cb5c4836b7a  receipt/thai.txt" | sha256sum -c; \
    unzip -qj onnxruntime.zip headers/onnxruntime_c_api.h jni/arm64-v8a/libonnxruntime.so -d receipt; \
    unzip -q build-tools_r36.1_linux.zip -d bt; unzip -q platform-36_r02.zip -d pl; \
    rm -rf $ANDROID_HOME/build-tools/*; mkdir -p $ANDROID_HOME/platforms; \
    mv bt/* $BUILD_TOOLS; mv pl/* $ANDROID_HOME/platforms/android-36; \
    mv bundletool.jar zxing.jar receipt $ANDROID_HOME/; rm -r bt pl *.zip; chmod -R a+rX $ANDROID_HOME
ENV PATH=$BUILD_TOOLS:$PATH
