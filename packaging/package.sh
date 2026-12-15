#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
app=build/Teleopen.app
version=$(plutil -extract CFBundleShortVersionString raw "$app/Contents/Info.plist")
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
out="dist/$version"
mkdir -p "$out/Casks"
zip="teleopen-$version-macos-universal.zip"
codesign --verify --deep --strict "$app"
for executable in Teleopen teleopen-core; do
    archs=$(lipo -archs "$app/Contents/MacOS/$executable")
    for arch in arm64 x86_64; do
        [[ " $archs " == *" $arch "* ]] || { echo "Missing $arch in $executable" >&2; exit 1; }
    done
done
ditto -c -k --keepParent "$app" "$out/$zip"
for arch in amd64 arm64; do
    name="teleopen-$version-linux-$arch"
    mkdir -p "$out/$name"
    CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
        -ldflags "-s -w -X main.version=$version" -o "$out/$name/teleopen" .
    cp LICENSE README.md "$out/$name/"
    COPYFILE_DISABLE=1 tar -C "$out/$name" -czf "$out/$name.tar.gz" teleopen LICENSE README.md
done
(cd "$out" && shasum -a 256 "$zip" teleopen-"$version"-linux-{arm64,amd64}.tar.gz > SHA256SUMS)
ruby packaging/cask.rb "$version" "$out/$zip" > "$out/Casks/teleopen.rb"
echo "Packages, checksums and cask written to $out"
