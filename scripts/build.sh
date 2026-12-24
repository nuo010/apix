#!/bin/sh
set -eu

if [ "$(uname -s)" != "Darwin" ]; then
    echo "Run build.sh on macOS; use build.ps1 on Windows." >&2
    exit 1
fi
cd "$(dirname "$0")/.."
arch=${1:-$(go env GOHOSTARCH)}
case "$arch" in
    amd64|arm64) ;;
    *) echo "Architecture must be amd64 or arm64." >&2; exit 1 ;;
esac
output_dir="dist/darwin-$arch"
mkdir -p "$output_dir"

go tool viva build --target darwin --arch "$arch" -o "$output_dir/apix"
go tool viva package --target darwin --arch "$arch" --format app,dmg,zip --no-sign \
    --program "$output_dir/apix" -o "$output_dir/apix.app"

print_size() {
    bytes=$1
    artifact=$2
    echo "$artifact: $bytes bytes"
}

print_size "$(stat -f %z "$output_dir/apix")" "$output_dir/apix"
# Sum file lengths, including the executable, Info.plist and generated .icns.
bundle_bytes=$(find "$output_dir/apix.app" -type f -exec stat -f %z {} + | awk '{sum += $1} END {printf "%.0f", sum}')
print_size "$bundle_bytes" "$output_dir/apix.app (all files)"
for artifact in "$output_dir"/apix-*-darwin-"$arch".dmg "$output_dir"/apix-*-darwin-"$arch".zip; do
    print_size "$(stat -f %z "$artifact")" "$artifact"
done
