#!/bin/sh
set -eu
cd "$(dirname "$0")"
target="${1:-}"
out="${2:-dist/$target}"
case "$target" in
  macos)
    if [ "$(go env GOHOSTOS)" != darwin ] || [ "$(go env GOHOSTARCH)" != arm64 ]; then
      echo 'Run the macOS build on a Mac with Apple silicon.' >&2
      exit 2
    fi
    app="$out/码云助手.app"
    mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
    cp packaging/macos/Info.plist "$app/Contents/Info.plist"
    cp packaging/macos/AppIcon.icns "$app/Contents/Resources/"
    MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -trimpath -tags production -ldflags '-s -w -extldflags=-mmacosx-version-min=13.0' -o "$app/Contents/MacOS/GiteeClassroom" .
    codesign --force --sign - "$app"
    codesign --verify --deep --strict "$app"
    ;;
  windows)
    mkdir -p "$out"
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -tags production -ldflags '-H windowsgui -s -w' -o "$out/GiteeClassroom.exe" .
    cp Windows-环境检查.cmd "$out/"
    ;;
  linux)
    mkdir -p "$out"
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -tags production,purego -ldflags '-s -w' -o "$out/GiteeClassroom-linux-amd64" .
    ;;
  *)
    printf '%s\n' 'Usage: sh build.sh macos|windows|linux [output-directory]' >&2
    exit 2
    ;;
esac
cp README.md BUILD.md 使用说明.md PLATFORM-SETUP.md WINDOWS-SETUP.md "$out/"
mkdir -p "$out/docs"
cp -R docs/screenshots "$out/docs/"
cp -R ThirdPartyNotices "$out/"
