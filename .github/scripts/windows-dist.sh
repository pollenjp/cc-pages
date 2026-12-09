#!/usr/bin/env bash
# Windows の cc-pages.exe を cross build し、Release に載せる zip と .sha256 を作る。
# release.yml の dist の job から呼ぶ。
#
#   bash .github/scripts/windows-dist.sh <版> <出す先のディレクトリ>
#
# 出すもの。dotfiles の Windows の runner などが名前と形に頼るので変えない:
#
#   cc-pages-windows-amd64.zip         直下に cc-pages.exe だけ
#   cc-pages-windows-amd64.zip.sha256  `<sha256 の 16 進>  <zip の名前>` の 1 行 (sha256sum の形)
#   cc-pages-windows-arm64.zip         同じ
#   cc-pages-windows-arm64.zip.sha256  同じ
#
# 版は -ldflags で main.version に埋め、cc-pages --version が出す (version.go)。
# 同じ commit と同じ Go からは同じ zip ができるように、exe の時刻を commit の時刻に
# そろえ、zip には余分な属性を入れない (zip -X)。GNU の touch と zip を使う
# (ubuntu の runner にある)。
set -eu -o pipefail

usage="usage: windows-dist.sh <版> <出す先のディレクトリ>"
version=${1:?${usage}}
dist_dir=${2:?${usage}}

# -ldflags に空白や引用符を混ぜない (tag の v0.1.0・v0.1.0-rc.1 と、dev-<commit> が通る)
if [[ ! ${version} =~ ^[0-9A-Za-z][0-9A-Za-z.+-]*$ ]]; then
  echo "windows-dist.sh: 版に使えない文字がある: ${version}" >&2
  exit 1
fi

root=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
mkdir -p -- "${dist_dir}"
dist_dir=$(cd -- "${dist_dir}" && pwd -P)
epoch=${SOURCE_DATE_EPOCH:-$(git -C "${root}" log -1 --format=%ct)}

work=$(mktemp -d)
trap 'rm -rf -- "${work}"' EXIT

# 先に両方の exe を build してから zip を出す。出す先が作業ツリーの中 (release.yml の dist) だと、
# 先に出した zip が git の追跡の外のファイルになり、後の build の build 情報に
# vcs.modified=true (版に +dirty) が残るため。
for arch in amd64 arm64; do
  mkdir -- "${work}/${arch}"
  (
    cd -- "${root}"
    CGO_ENABLED=0 GOOS=windows GOARCH="${arch}" \
      go build -trimpath -ldflags "-s -w -X main.version=${version}" -o "${work}/${arch}/cc-pages.exe" .
  )
  touch -d "@${epoch}" -- "${work}/${arch}/cc-pages.exe"
done

for arch in amd64 arm64; do
  name="cc-pages-windows-${arch}.zip"
  rm -f -- "${dist_dir}/${name}"
  (cd -- "${work}/${arch}" && TZ=UTC zip -q -X "${dist_dir}/${name}" cc-pages.exe)
  # 名前だけを書く (パスごと渡すと .sha256 にパスが入り、落とした先で突き合わせられない)
  (cd -- "${dist_dir}" && sha256sum -- "${name}" >"${name}.sha256")
done

ls -l -- "${dist_dir}"
