#!/bin/bash
set -eu
cd "$(dirname "$0")"
export CGO_ENABLED=0 GOARCH=amd64
GOOS=windows go build -trimpath -ldflags="-s -w" -o Mi9Screen.exe .
GOOS=linux go build -trimpath -ldflags="-s -w" -o Mi9Screen .
