#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ANDROID_HOME=${ANDROID_HOME:-/usr/lib/android-sdk}
export PATH="$ANDROID_HOME/build-tools/35.0.0:$PATH"
jar="$ANDROID_HOME/platforms/android-35/android.jar"
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
mkdir -p dist "$out/c"
aapt package -f -M android/AndroidManifest.xml -S android/res -I "$jar" -F "$out/base.apk"
javac --release 11 -encoding UTF-8 -cp "$jar:android/lib/*" -d "$out/c" android/src/*.java
d8 --min-api 30 --lib "$jar" --output "$out" "$out"/c/dev/fannis/mi9screen/*.class android/lib/*.jar
(cd "$out"; aapt add base.apk classes.dex; cp "$OLDPWD/android/lib/LICENSE-ZXing.txt" .; aapt add base.apk LICENSE-ZXing.txt)
zipalign -f 4 "$out/base.apk" "$out/align.apk"
keys=${MI9_KEYS:-$HOME/.local/share/mi9screen-signing}
umask 077
mkdir -p "$keys"
if [[ ! -f "$keys/local.p12" ]]; then
 openssl rand -hex 24 > "$keys/pass"
 keytool -genkeypair -keystore "$keys/local.p12" -storepass:file "$keys/pass" -alias mi9 -keyalg RSA -keysize 3072 -validity 10000 -dname "CN=Mi9 Screen Local"
fi
apk=dist/Mi9Screen-4.3.apk
apksigner sign --ks "$keys/local.p12" --ks-pass file:"$keys/pass" --out "$apk" "$out/align.apk"
chmod 644 "$apk"
apksigner verify --verbose "$apk"
