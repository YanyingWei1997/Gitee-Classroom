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
    MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -trimpath -tags production -ldflags '-s -w -extldflags=-mmacosx-version-min=13.0' -o "$app/Contents/MacOS/GiteeClassroom" ./app
    codesign --force --sign - "$app"
    codesign --verify --deep --strict "$app"
    ;;
  windows)
    out="${2:-dist/windows-portable}"
    mkdir -p "$out"
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -tags production -ldflags '-H windowsgui -s -w -X main.desktopLoginMode=token-only' -o "$out/GiteeClassroom.exe" ./app
    exit 0
    ;;
  windows-release)
    out="${2:-dist/windows-one-click}"
    if [ -z "${GITEE_WINDOWS_MINGIT:-}" ] || [ -z "${GITEE_WINDOWS_WEBVIEW2:-}" ]; then
      printf '%s\n' 'Bundled Windows builds require GITEE_WINDOWS_MINGIT and GITEE_WINDOWS_WEBVIEW2. See docs/BUILD.md.' >&2
      exit 2
    fi
    mkdir -p temp
    work=$(mktemp -d "$PWD/temp/build-windows-payload.XXXXXX")
    trap 'rm -f "$work/overlay.json" "$work/MinGit.zip" "$work/WebView2.exe"; rmdir "$work"' EXIT
    cp -- "$GITEE_WINDOWS_MINGIT" "$work/MinGit.zip"
    cp -- "$GITEE_WINDOWS_WEBVIEW2" "$work/WebView2.exe"
    GOOS=$(go env GOHOSTOS) GOARCH=$(go env GOHOSTARCH) go run ./cmd/windows-payload "$work/MinGit.zip" "$work/WebView2.exe" >"$work/overlay.json"
    mkdir -p "$out"
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -overlay "$work/overlay.json" -tags production,offline_bundle -ldflags '-H windowsgui -s -w -X main.desktopLoginMode=token-only' -o "$out/GiteeClassroom.exe" ./app
    exit 0
    ;;
  linux)
    mkdir -p "$out"
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -tags production,purego -ldflags '-s -w' -o "$out/GiteeClassroom-linux-amd64" ./app
    ;;
  *)
    printf '%s\n' 'Usage: sh build.sh macos|windows|windows-release|linux [output-directory]' >&2
    exit 2
    ;;
esac
cp README.md LICENSE "$out/"
mkdir -p "$out/docs" "$out/app/ui" "$out/packaging"
cp -R docs/. "$out/docs/"
cp app/ui/tray.png "$out/app/ui/"
cp -R packaging/ThirdPartyNotices "$out/packaging/"
