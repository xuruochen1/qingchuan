#!/bin/bash
# Run on macOS with Go, lipo, codesign and ditto. No network access required.
set -euo pipefail
cd "$(dirname "$0")"
export CGO_ENABLED=0
out="${OUT_DIR:-$PWD/dist/轻传-1.1}"
build="$(mktemp -d)"
trap 'rm -rf -- "$build"' EXIT
app="$build/轻传.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$out"
cp packaging/Info.plist "$app/Contents/"
cp packaging/Light.icns "$app/Contents/Resources/"
for arch in arm64 amd64; do
  GOOS=darwin GOARCH="$arch" go build -mod=vendor -buildvcs=false -trimpath -ldflags='-s -w' -o "$build/mac-$arch" . &
  mac=$!
  GOOS=windows GOARCH="$arch" go build -mod=vendor -buildvcs=false -trimpath -ldflags='-H=windowsgui -s -w' -o "$build/QingChuan-$arch.exe" . &
  win=$!
  wait "$mac"
  wait "$win"
done
lipo -create "$build/mac-amd64" "$build/mac-arm64" -output "$app/Contents/MacOS/QingChuan"
codesign --force --sign - --timestamp=none "$app"
codesign --verify --strict "$app"
ditto "$app" "$out/轻传.app"
ditto --norsrc -c -k --keepParent "$app" "$out/QingChuan-macOS-universal.zip"
cp "$build/QingChuan-amd64.exe" "$out/QingChuan-Windows-x64.exe"
cp "$build/QingChuan-arm64.exe" "$out/QingChuan-Windows-ARM64.exe"
cp packaging/使用说明.txt "$out/Quickstart-zh-CN.txt"
cp LICENSE "$out/LICENSE.txt"
cp THIRD-PARTY-NOTICES.txt "$out/"
(cd "$out" && shasum -a 256 QingChuan-macOS-universal.zip QingChuan-Windows-{x64,ARM64}.exe Quickstart-zh-CN.txt LICENSE.txt THIRD-PARTY-NOTICES.txt > SHA256SUMS.txt)
echo "构建完成 $out"
