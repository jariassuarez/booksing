#!/bin/sh
# Build the Windows GUI and a Type 2 AppImage on Linux x86-64.
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist
work=$(mktemp -d dist/.packaging.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
app=$work/Booksing.AppDir
mkdir -p "$app/usr/bin" "$app/usr/share/doc/booksing"

# The published continuous runtime changes over time. Check the reviewed digest
# before packaging a download, or supply a local copy with APPIMAGE_RUNTIME.
runtime=${APPIMAGE_RUNTIME:-$work/runtime-x86_64}
if [ -z "${APPIMAGE_RUNTIME:-}" ]; then
    curl -fsSL https://github.com/AppImage/type2-runtime/releases/download/continuous/runtime-x86_64 -o "$runtime"
fi
echo "617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46  $runtime" | sha256sum --check

export CGO_ENABLED=0 GOARCH=amd64
# Windows ships as a plain executable. Compress the same embedded renderer
# used by regular builds without modifying the source tree or Go module cache.
pdfium=$(go list -f '{{.Dir}}' github.com/klippa-app/go-pdfium/webassembly)
wasm=$pdfium/pdfium.wasm
gzip -9 -n -c "$wasm" > "$work/pdfium.wasm.gz"
gzip -dc "$work/pdfium.wasm.gz" | cmp - "$wasm"
printf '{"Replace":{"internal/pdfcover/pdfium.wasm.gz":"%s/pdfium.wasm.gz"}}\n' "$work" > "$work/overlay.json"
GOOS=windows go build -overlay "$work/overlay.json" -tags packedpdf -trimpath -ldflags="-s -w -H=windowsgui" -o "$work/Booksing.exe" ./cmd/booksing
zip -q -9 -X -j "$work/Booksing-windows-amd64.zip" "$work/Booksing.exe"
GOOS=linux go build -trimpath -ldflags="-s -w" -o "$app/usr/bin/booksing" ./cmd/booksing
cp includes/booksing.desktop "$app/"
cp web/public/book.png "$app/booksing.png"
cp LICENSE "$app/usr/share/doc/booksing/"
ln -s booksing.png "$app/.DirIcon"
ln -s usr/bin/booksing "$app/AppRun"

# Type 2 uses an ELF runtime followed directly by its SquashFS filesystem.
mksquashfs "$app" "$work/root.squashfs" -noappend -all-root -no-xattrs -comp zstd -Xcompression-level 19 -b 1M -no-progress -quiet
cat "$runtime" "$work/root.squashfs" > "$work/Booksing-x86_64.AppImage"
chmod +x "$work/Booksing-x86_64.AppImage"
test "$("$work/Booksing-x86_64.AppImage" --appimage-extract-and-run --version)" = "Booksing $(cat internal/version/VERSION)"
cp "$app/usr/bin/booksing" dist/Booksing-linux-amd64
mv "$work/Booksing.exe" "$work/Booksing-windows-amd64.zip" "$work/Booksing-x86_64.AppImage" dist/
(cd dist && sha256sum Booksing.exe Booksing-windows-amd64.zip Booksing-x86_64.AppImage > SHA256SUMS)
