#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
version=${VERSION:-0.1.0}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Expected VERSION=X.Y.Z" >&2; exit 1; }
identity=${TELEOPEN_SIGN_IDENTITY:-$(security find-identity -v -p codesigning | awk '/"Apple Development:/ {print $2}')}
if [[ "$identity" != "-" && -z "$identity" ]]; then
    echo "No Apple Development identity found. Using ad hoc signing for local development." >&2
    identity=-
elif [[ "$identity" == *$'\n'* ]]; then
    echo "Set TELEOPEN_SIGN_IDENTITY to a single certificate fingerprint." >&2
    exit 1
fi
sign=(--force --sign "$identity" --timestamp=none)
go test ./...
mkdir -p build
work=$(mktemp -d build/package.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
app=$work/Teleopen.app
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$work/Teleopen.iconset"
swift mac/Icons.swift "$work/Teleopen.iconset"
iconutil -c icns -o "$app/Contents/Resources/Teleopen.icns" "$work/Teleopen.iconset"
cp docs/icon-small.svg "$app/Contents/Resources/"
cp mac/Info.plist "$app/Contents/"
plutil -replace CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$app/Contents/Info.plist"
for arch in arm64 x86_64; do
    goarch=$arch
    if [[ "$arch" == x86_64 ]]; then goarch=amd64; fi
    swiftc -O -swift-version 5 -target "$arch-apple-macosx14.0" mac/Teleopen.swift -o "$work/ui-$arch"
    CGO_CFLAGS="-O2 -mmacosx-version-min=14.0" CGO_LDFLAGS="-mmacosx-version-min=14.0" MACOSX_DEPLOYMENT_TARGET=14.0 CGO_ENABLED=1 GOOS=darwin GOARCH=$goarch \
        go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$work/core-$arch" .
done
lipo -create "$work/ui-arm64" "$work/ui-x86_64" -output "$app/Contents/MacOS/Teleopen"
lipo -create "$work/core-arm64" "$work/core-x86_64" -output "$app/Contents/MacOS/teleopen-core"
codesign "${sign[@]}" --identifier local.teleopen.core "$app/Contents/MacOS/teleopen-core"
codesign "${sign[@]}" "$app"
codesign --verify --deep --strict "$app"
ditto "$app" build/Teleopen.app
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$version" -o build/teleopen .
