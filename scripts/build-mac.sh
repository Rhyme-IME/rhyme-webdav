#!/bin/bash
# 构建 macOS 程序 dist/RimeSync.app，只需要命令行工具和 Go。默认同时支持 Apple 芯片和 Intel。
# 用法：scripts/build-mac.sh [arm64] [x86_64]
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
app="$root/dist/RimeSync.app"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
architectures=("$@")
[ $# -gt 0 ] || architectures=(arm64 x86_64)

apps=() engines=()
for architecture in "${architectures[@]}"; do
  target="$architecture-apple-macosx14.0"
  swiftc -O -swift-version 5 -target "$target" "$root"/mac/*.swift -o "$work/app-$architecture"
  (cd "$root" && CGO_ENABLED=1 GOOS=darwin GOARCH="${architecture/x86_64/amd64}" CC="clang -target $target" \
    go build -trimpath -ldflags="-s -w" -o "$work/engine-$architecture" ./cmd/rime-sync)
  apps+=("$work/app-$architecture") engines+=("$work/engine-$architecture")
done

icons="$work/icon.iconset"
mkdir "$icons"
for size in 16 32 128 256; do
  sips -z $size $size "$root/desktop/Assets/icon.png" --out "$icons/icon_${size}x$size.png" > /dev/null
done
cp "$icons/icon_32x32.png" "$icons/icon_16x16@2x.png"
cp "$icons/icon_256x256.png" "$icons/icon_128x128@2x.png"

rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$root/mac/Info.plist" "$app/Contents/"
iconutil -c icns "$icons" -o "$app/Contents/Resources/icon.icns"
lipo -create "${apps[@]}" -output "$app/Contents/MacOS/RimeSync"
lipo -create "${engines[@]}" -output "$app/Contents/MacOS/rime-sync"
# 没有开发者证书，使用临时签名。Apple 芯片不运行没有签名的程序。
codesign --force --sign - --identifier dev.sor85.rime-sync "$app/Contents/MacOS/rime-sync"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
echo "已生成 $app"
