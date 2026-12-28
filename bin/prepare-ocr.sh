#!/bin/sh
# Build the isolated offline helper and package only this target's runtime.
set -eu
cd "$(dirname "$0")/.."
platform=${1:-$(go env GOOS)}
case "$platform" in
    linux) digest=18a248af0c666639071cfa94154dfa44677c7fb86e4b0e95be15694b13f7c481; worker=ocrworker ;;
    windows) digest=587301e6ba314c11cd27780dbee809e4889f820e7f7ef4a6311be749d7e17c31; worker=ocrworker.exe ;;
    *) echo "Unsupported OCR platform: $platform" >&2; exit 1 ;;
esac
cache=${BOOKSING_OCR_CACHE:-dist/ocr-cache}
mkdir -p "$cache" dist
work=$(mktemp -d "$PWD/dist/.ocr.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
bundle=$work/files
mkdir "$bundle"

# A populated cache also permits offline packaging. Verify cached inputs too.
fetch() {
    file=$cache/${1##*/}
    if [ ! -f "$file" ]; then
        curl -fsSL --retry 2 --max-time 180 "$1" -o "$work/download"
        echo "$2  $work/download" | sha256sum --check
        mv "$work/download" "$file"
    else
        echo "$2  $file" | sha256sum --check
    fi
}
fetch "https://github.com/chennqqi/go-rapidocr/releases/download/v0.1.2/lib-$platform-x64.tar.gz" "$digest"
if [ "$platform" = linux ]; then
    tar -xzf "$file" -C "$bundle" ./libRapidOcrOnnx.so
else
    tar -xzf "$file" -C "$bundle" --wildcards './*.dll'
fi

model() {
    fetch "https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.10.0/$1" "$2"
    cp "$file" "$bundle/"
}
model onnx/PP-OCRv5/det/ch_PP-OCRv5_det_mobile.onnx 4d97c44a20d30a81aad087d6a396b08f786c4635742afc391f6621f5c6ae78ae
model onnx/PP-OCRv4/cls/ch_ppocr_mobile_v2.0_cls_mobile.onnx e47acedf663230f8863ff1ab0e64dd2d82b838fceb5957146dab185a89d6215c
model onnx/PP-OCRv5/rec/latin_PP-OCRv5_rec_mobile.onnx b20bd37c168a570f583afbc8cd7925603890efbcdc000a59e22c269d160b5f5a
model paddle/PP-OCRv5/rec/latin_PP-OCRv5_rec_mobile/ppocrv5_latin_dict.txt 3c0a8a79b612653c25f765271714f71281e4e955962c153e272b7b8c1d2b13ff
fetch https://raw.githubusercontent.com/microsoft/onnxruntime/v1.20.1/LICENSE 2f07c72751aed99790b8a4869cf2311df85a860b22ded05fa22803587a48922c
cp "$file" "$bundle/LICENSE-onnxruntime"
fetch https://raw.githubusercontent.com/microsoft/onnxruntime/v1.20.1/ThirdPartyNotices.txt cf7342f7ba482ef715ae58f5f497a8d3564fa255164175aea324cd293c5701a0
cp "$file" "$bundle/"

(
    cd internal/ocrworker
    export CGO_ENABLED=0 GOARCH=amd64 GOOS=$platform
    go build -trimpath -ldflags="-s -w" -o "$bundle/$worker" .
    go list -deps -f '{{with .Module}}{{if not .Main}}{{.Dir}}{{end}}{{end}}' . > "$work/modules"
    sort -u "$work/modules" | while read -r dir; do
        [ -n "$dir" ] || continue
        cp "$dir/LICENSE" "$bundle/LICENSE-$(basename "$dir")"
    done
)
(cd "$bundle" && zip -qX "$work/bundle.zip" ./*)
mv "$work/bundle.zip" "ocr/$platform/bundle.zip"
