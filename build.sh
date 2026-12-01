#!/bin/sh
set -e
cd "$(dirname "$0")"
export PATH="$HOME/.local/go/bin:$PATH"
mkdir -p dist
for target in windows linux; do
  dir="dist/Tally-$target"
  exe=tally
  [ "$target" = windows ] && exe=tally.exe
  mkdir -p "$dir/media/music" "$dir/media/videos" "$dir/media/images" "$dir/media/slides" "$dir/media/sounds"
  GOOS=$target GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$dir/$exe" .
  if [ "$target" = windows ]; then sed 's/$/\r/' README.txt > "$dir/README.txt"; else cp README.txt "$dir/README.txt"; fi
  stage=$(mktemp -d)
  mkdir -p "$stage/Tally-$target/media/music" "$stage/Tally-$target/media/videos" "$stage/Tally-$target/media/images" "$stage/Tally-$target/media/slides" "$stage/Tally-$target/media/sounds"
  cp "$dir/$exe" "$dir/README.txt" "$stage/Tally-$target/"
  rm -f "dist/Tally-$target.zip"
  (cd "$stage" && zip -qr "$OLDPWD/dist/Tally-$target.zip" "Tally-$target")
  rm -rf "$stage"
done
ls -la dist
