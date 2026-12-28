#!/bin/bash
set -eu
cd "$(dirname "$0")"
mkdir -p dist
zip -q dist/Mi9Screen-4.3-Windows-x64.zip Mi9Screen.exe USB.cmd README.md LICENSE NOTICE.txt *.url
tar -czf dist/Mi9Screen-4.3-Linux-x64.tar.gz Mi9Screen bridge.py capture lan-allow README.md LICENSE NOTICE.txt
tar -czf dist/Mi9Screen-4.3-Source.tar.gz android internal *.go go.mod go.sum vendor native build.sh package.sh release.sh discover.py bridge.py lan-allow panel.html screen.html tests README.md LICENSE NOTICE.txt USB.cmd *.url
cd dist
sha256sum Mi9Screen-4.3.apk Mi9Screen-4.3-*.gz Mi9Screen-4.3-*.zip > SHA256SUMS-4.3
unzip -tq Mi9Screen-4.3-Windows-x64.zip
sha256sum -c SHA256SUMS-4.3
