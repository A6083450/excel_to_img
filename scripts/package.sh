#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
root="$PWD"
target="${1:-all}"
case "$target" in
    all|windows|mac) ;;
    *) echo "用法：scripts/package.sh [all|windows|mac]" >&2; exit 2 ;;
esac
mkdir -p "$root/build"
tools="$(mktemp -d /tmp/excelimage-package.XXXXXX)"
trap 'rm -rf -- "$tools"' EXIT

version="$(sed -n 's/^version = "\([^"]*\)"$/\1/p' viva.toml)"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo 'viva.toml 中的版本无效' >&2; exit 1; }

quantizer_source=pngquant-3.0.3
crate="$tools/$quantizer_source.crate"
curl -fsSL --retry 2 "https://static.crates.io/crates/pngquant/$quantizer_source.crate" -o "$crate"
echo "68a12bdd8825f9989f4ee9a6ab0b42727dae57728b939ef63453366697a07232  $crate" | shasum -a 256 -c -
tar -xzf "$crate" -C "$tools"
manifest="$tools/$quantizer_source/Cargo.toml"
export RUSTC="$(rustup which --toolchain stable rustc)"
cargo_args=(--manifest-path "$manifest" --target-dir "$tools/cargo-target" --release --locked
    --no-default-features)

go mod download all
go list -m -f '{{if not .Main}}{{.Path}} {{.Dir}}{{end}}' all > "$tools/go-modules"
licenses="$tools/GO_DEPENDENCY_LICENSES.txt"
while read -r module dir; do
    [[ -n "$module" ]] || continue
    for notice in "$dir"/LICENSE* "$dir"/COPYING* "$dir"/NOTICE* "$dir"/THIRD_PARTY_NOTICES.md; do
        [[ -f "$notice" ]] || continue
        printf '\n%s — %s\n\n' "$module" "${notice##*/}"
        cat "$notice"
    done
done < "$tools/go-modules" > "$licenses"

if [[ "$target" = all || "$target" = windows ]]; then
    CC_x86_64_pc_windows_gnu=x86_64-w64-mingw32-gcc \
    CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER=x86_64-w64-mingw32-gcc \
    RUSTFLAGS='-C target-feature=+crt-static' \
        rustup run stable cargo build "${cargo_args[@]}" --target x86_64-pc-windows-gnu \
            --features png-static,z-static
    CGO_ENABLED=1 go tool viva package --target windows --arch amd64 --format zip --no-sign \
        --file "$tools/cargo-target/x86_64-pc-windows-gnu/release/pngquant.exe=bin/pngquant.exe" \
        --file "$tools/$quantizer_source/COPYRIGHT=bin/pngquant-COPYRIGHT" \
        --file "$licenses=GO_DEPENDENCY_LICENSES.txt" \
        --file "$root/THIRD_PARTY_NOTICES.md=THIRD_PARTY_NOTICES.md" -o "$root/build"
fi

if [[ "$target" = all || "$target" = mac ]]; then
    # The locked libpng looks for the classic Mac fp.h unless math.h is already included.
    mac_header="$tools/$quantizer_source/macos-compat.h"
    cat > "$mac_header" <<'EOF'
#ifndef __ASSEMBLER__
#include <math.h>
#endif
EOF
    CFLAGS_aarch64_apple_darwin="-include $mac_header" MACOSX_DEPLOYMENT_TARGET=13.0 \
        rustup run stable cargo build "${cargo_args[@]}" --target aarch64-apple-darwin \
        --features png-static
    CGO_ENABLED=1 go tool viva package --target darwin --arch arm64 --format app --no-sign -o "$root/build/ExcelImage.app"

    bundle="$root/build/ExcelImage.app"
    helper="$bundle/Contents/Helpers/pngquant"
    resources="$bundle/Contents/Resources"
    mkdir -p "$(dirname "$helper")" "$resources"
    install -m 0755 "$tools/cargo-target/aarch64-apple-darwin/release/pngquant" "$helper"
    cp "$tools/$quantizer_source/COPYRIGHT" "$resources/pngquant-COPYRIGHT"
    cp "$licenses" THIRD_PARTY_NOTICES.md "$resources/"
    codesign --force --sign - "$helper"
    codesign --force --sign - "$bundle"
    codesign --verify --deep --strict "$bundle"
    stem="ExcelImage-$version-macos-arm64"
    ditto -c -k --keepParent "$bundle" "$tools/$stem.zip"
    mkdir "$tools/dmg"
    ditto "$bundle" "$tools/dmg/ExcelImage.app"
    ln -s /Applications "$tools/dmg/Applications"
    hdiutil makehybrid -hfs -hfs-volume-name "ExcelImage" -o "$tools/hybrid.dmg" "$tools/dmg"
    hdiutil convert "$tools/hybrid.dmg" -format UDZO -o "$tools/$stem.dmg"
    mv -f "$tools/$stem.zip" "$tools/$stem.dmg" "$root/build/"

    # Both binaries use this locked source tree and the build flags above.
    (
        cd "$tools/$quantizer_source"
        mkdir .cargo
        rustup run stable cargo vendor --locked vendor > .cargo/config.toml
    )
    tar -czf "$tools/$quantizer_source-source.tar.gz" -C "$tools" "$quantizer_source"
    mv -f "$tools/$quantizer_source-source.tar.gz" "$root/build/"
fi
