#!/bin/bash
# Rebuild the WeebClone Mihon extension APK.
# Prerequisites (all under ~/workspace/system/):
#   android/jdk-17.0.11+9, android/cmdline-tools, android/sdk,
#   kotlin/kc230 (kotlinc 2.3.x), gradle not required.
# Network: needs the sandbox egress proxy; Java cannot use it directly
# (rotating auth + IPv6 interception). For dependency downloads this script
# uses curl (works). No Java networking is required at build time.
set -e
export JAVA_HOME=~/workspace/system/android/jdk-17.0.11+9
export ANDROID_HOME=~/workspace/system/android/sdk
export ANDROID_SDK_ROOT=$ANDROID_HOME
export PATH=$JAVA_HOME/bin:$PATH
BT=$ANDROID_HOME/build-tools/34.0.0
cd "$(dirname "$0")"

# Version authority is gradle.properties (§3.8) — read, never hard-code.
EXT_VERSION_CODE=$(grep '^extVersionCode=' gradle.properties | cut -d= -f2)
EXT_VERSION_NAME=$(grep '^extVersionName=' gradle.properties | cut -d= -f2)
KC=~/workspace/system/kotlin/kc230/kotlinc
ANDROID_JAR=$ANDROID_HOME/platforms/android-34/android.jar
CP="$ANDROID_JAR:libs/extensions-lib-classes.jar:libs/okhttp-4.12.0.jar:libs/okio-jvm-3.9.0.jar:libs/rxjava-1.3.8.jar:libs/kotlinx-serialization-json-jvm-1.7.3.jar:libs/kotlinx-serialization-core-jvm-1.7.3.jar"

rm -rf out/classes out/classes.jar out/dex out/apk/*.apk
mkdir -p out/classes out/dex out/apk

echo "== BuildConfig (generated; Gradle generates the same in its path) =="
API_BASE_URL=$(grep '^apiBaseUrl=' gradle.properties | cut -d= -f2)
mkdir -p out/gen/eu/kanade/tachiyomi/extension/en/weebclone
cat > out/gen/eu/kanade/tachiyomi/extension/en/weebclone/BuildConfig.kt <<KTEOF
package eu.kanade.tachiyomi.extension.en.weebclone

object BuildConfig {
    const val API_BASE_URL = "$API_BASE_URL"
}
KTEOF

echo "== kotlinc =="
$KC/bin/kotlinc weebclone/src/main/java/eu/kanade/tachiyomi/extension/en/weebclone/WeebClone.kt \
  out/gen/eu/kanade/tachiyomi/extension/en/weebclone/BuildConfig.kt \
  -cp "$CP" -Xplugin=$KC/lib/kotlinx-serialization-compiler-plugin.jar -d out/classes
jar cf out/classes.jar -C out/classes .

echo "== d8 =="
$BT/d8 --lib "$ANDROID_JAR" --min-api 21 --output out/dex \
  out/classes.jar libs/kotlinx-serialization-json-jvm-1.7.3.jar libs/kotlinx-serialization-core-jvm-1.7.3.jar 2>/dev/null

echo "== aapt2 compile + link =="
rm -rf out/res
mkdir -p out/res
$BT/aapt2 compile --dir weebclone/src/main/res -o out/res/res.zip
$BT/aapt2 link -o out/apk/base.apk --manifest weebclone/src/main/AndroidManifest.xml \
  -I "$ANDROID_JAR" --min-sdk-version 21 --target-sdk-version 34 \
  --version-code "$EXT_VERSION_CODE" --version-name "$EXT_VERSION_NAME" out/res/res.zip

python3 -c "
import zipfile, shutil
shutil.copy('out/apk/base.apk', 'out/apk/weebclone-debug.apk')
with zipfile.ZipFile('out/apk/weebclone-debug.apk', 'a', zipfile.ZIP_STORED) as z:
    z.write('out/dex/classes.dex', 'classes.dex')
"

echo "== zipalign + sign =="
$BT/zipalign -f 4 out/apk/weebclone-debug.apk out/apk/weebclone-aligned.apk
if [ ! -f ~/.android/debug.keystore ]; then
  mkdir -p ~/.android
  keytool -genkeypair -keystore ~/.android/debug.keystore -storepass android \
    -keypass android -alias androiddebugkey -keyalg RSA -keysize 2048 \
    -validity 10950 -dname "CN=Android Debug,O=Android,C=US"
fi
$BT/apksigner sign --ks ~/.android/debug.keystore --ks-pass pass:android \
  --key-pass pass:android --out out/apk/weebclone-signed.apk out/apk/weebclone-aligned.apk
$BT/apksigner verify out/apk/weebclone-signed.apk
$BT/aapt dump badging out/apk/weebclone-signed.apk | head -2
echo "OK: out/apk/weebclone-signed.apk"
