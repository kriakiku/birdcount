#!/bin/sh
set -eu

arch="$1"
out="$2"
resvg=https://github.com/linebender/resvg/releases/download/v0.51.0
inter=https://raw.githubusercontent.com/google/fonts/dbfdcd6cf817c18d0ea706577a40d9c490f2d821/ofl/inter

fetch() {
  for wait in 2 5 10 20 40 0; do
    wget -q -O "$2" "$1" && break
    [ "$wait" != 0 ] || return 1
    sleep "$wait"
  done
  echo "$3  $2" | sha256sum -c - >/dev/null
}

mkdir -p "$out/bin" "$out/fonts"
tmp="$(mktemp -d)"
case "$arch" in
  amd64)
    fetch "$resvg/resvg-linux-x86_64.tar.gz" "$tmp/resvg.tgz" e2a3e1fd663fe4d1bb9569b8080dd86115194a47cdf3462c98bdcb2f1c453bb8
    fetch "$resvg/usvg-linux-x86_64.tar.gz" "$tmp/usvg.tgz" 8a0e61fb109b12c0599630b2ae1e8f64ec6236aabb66a9829cc38a48458bf30f
    ;;
  arm64)
    fetch "$resvg/resvg-linux-aarch64.tar.gz" "$tmp/resvg.tgz" 1446361095f6adec060b7fdab67aa41c3fc223d370fb99e3974d117c5dbe24cd
    fetch "$resvg/usvg-linux-aarch64.tar.gz" "$tmp/usvg.tgz" 30208324e6bebf0a500eb8b72ae9cb01255471fff94e9e3415689cc042007de2
    ;;
  *) echo "unsupported architecture: $arch" >&2; exit 1 ;;
esac
tar -xzf "$tmp/resvg.tgz" -C "$out/bin"
tar -xzf "$tmp/usvg.tgz" -C "$out/bin"
fetch "$inter/Inter%5Bopsz,wght%5D.ttf" "$out/fonts/Inter.ttf" 29160a80ff49ddcab2c97711247e08b1fab27a484a329ce8b813d820dc559031
fetch "$inter/OFL.txt" "$out/fonts/OFL.txt" 5b9321a4298cfeb6b34354164a1c3afc3db114569984c502b9b35d988fd58c57
