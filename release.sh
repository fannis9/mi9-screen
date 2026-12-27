#!/bin/bash
set -eu
cd "$(dirname "$0")"
mkdir -p dist
zip -q dist/Mi9Screen-4.1-Windows-x64.zip Mi9Screen.exe USB.cmd README.md NOTICE.txt *.url
tar -czf dist/Mi9Screen-4.1-Linux-x64.tar.gz Mi9Screen bridge.py capture lan-allow README.md NOTICE.txt
tar -czf dist/Mi9Screen-4.1-Source.tar.gz android *.go go.mod go.sum vendor native build.sh package.sh release.sh bridge.py lan-allow panel.html screen.html tests README.md NOTICE.txt USB.cmd *.url
cd dist
sha256sum Mi9Screen-4.1.apk Mi9Screen-4.1-*.gz Mi9Screen-4.1-*.zip > SHA256SUMS
unzip -tq Mi9Screen-4.1-Windows-x64.zip
sha256sum -c SHA256SUMS
