#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

target_os=${1:-$(go env GOOS)}
target_arch=${2:-$(go env GOARCH)}
output=${3:-dist}
case "$target_os/$target_arch" in
  linux/amd64) cgo=1; flavor=sqlite ;;
  linux/arm64|windows/amd64|darwin/amd64|darwin/arm64) cgo=0; flavor=portable ;;
  *) echo "Unsupported alpha target: $target_os/$target_arch" >&2; exit 1 ;;
esac

export GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED="$cgo"
tag=v0.1.0-alpha
package="aniloom-$tag-$target_os-$target_arch-$flavor"
mkdir -p "$output"
output=$(cd "$output" && pwd)
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
bundle="$stage/$package"
mkdir -p "$bundle/licenses"
binary=aniloom
if [[ $target_os == windows ]]; then binary=aniloom.exe; fi

go build -mod=readonly -trimpath -o "$bundle/$binary" ./cmd/aniloom
cp LICENSE README.md docs/THIRD_PARTY.md "$bundle/"
cp "$(go env GOROOT)/LICENSE" "$bundle/licenses/Go-LICENSE"
if [[ -f "$(go env GOROOT)/PATENTS" ]]; then cp "$(go env GOROOT)/PATENTS" "$bundle/licenses/Go-PATENTS"; fi
cp internal/tui/fonts/OFL.txt "$bundle/licenses/GoAnime-Glyphs-OFL.txt"
cp internal/scraper/cfsolver/profile/LICENSE-cfsolve "$bundle/licenses/cfsolve-LICENSE"
if [[ $target_os == windows ]]; then
  cp internal/tui/assets/README.md "$bundle/licenses/Windows-Terminal.md"
  unzip -p internal/tui/assets/WindowsTerminal_x64.zip '*/NOTICE.html' > "$bundle/licenses/Windows-Terminal-NOTICE.html" ||
    unzip -p internal/tui/assets/WindowsTerminal_x64.zip 'NOTICE.html' > "$bundle/licenses/Windows-Terminal-NOTICE.html"
fi

go list -mod=readonly -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/aniloom |
  LC_ALL=C sort -u > "$stage/modules"
shopt -s nullglob nocaseglob
while IFS='|' read -r module version directory; do
  [[ -n $module ]] || continue
  dest="$bundle/licenses/$module@$version"
  mkdir -p "$dest"
  found=false
  for notice in "$directory"/LICENSE* "$directory"/COPYING* "$directory"/NOTICE* "$directory"/COPYRIGHT* "$directory"/PATENTS*; do
    if [[ -f $notice ]]; then cp "$notice" "$dest/"; found=true; fi
  done
  if [[ $found == false ]]; then
    echo "Review missing license or notice for $module $version" >&2
    exit 1
  fi
  printf '%s %s\n' "$module" "$version" >> "$bundle/licenses/modules.txt"
done < "$stage/modules"

cat > "$bundle/QUICKSTART.txt" <<EOF_START
AniLoom $tag ($target_os/$target_arch, $flavor)

Run $binary --version and $binary doctor, then launch $binary.
Install MPV separately for native playback. Linux JavaScript providers also
require Bubblewrap and working unprivileged namespaces.

The sqlite build supports watch history and resume.
Portable builds are experimental and omit SQLite history and resume.

Source and issues: https://github.com/SeltikHD/AniLoom
EOF_START

tar -C "$stage" -czf "$output/$package.tar.gz" "$package"
(
  cd "$output"
  sha256sum "$package.tar.gz" > "$package.tar.gz.sha256"
)
printf '%s\n' "$output/$package.tar.gz"
