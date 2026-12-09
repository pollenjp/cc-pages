#!/usr/bin/env bash
# Release の本文を出す: CHANGELOG.md のその版の節と、asset の説明。release.yml から呼ぶ。
#
#   bash .github/scripts/release-notes.sh [<tag>]
#
# <tag> は v<版> か v<版>-<pre-release> (v0.1.0-rc.1 など)。rc でも本文は <版> の節から作る。
# <tag> を省くと、CHANGELOG.md のいちばん上の節 (新しい版) を出す。release.yml は PR でも
# 省いた形で流し、CHANGELOG.md の書き方の崩れを tag より前に見つける。
#
# 節は見出し `## <版> — <日付>` の次の行から、次の `## ` の前まで。tag の形が違う・節が
# 無い・空のときは、理由を stderr に出して 1 で終わる (stdout には何も出さない)。
# release.yml はそこで止まり、下書きの Release を作らない。
set -eu -o pipefail

root=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
changelog="${root}/CHANGELOG.md"

die() {
  echo "release-notes.sh: $*" >&2
  exit 1
}

semver='[0-9]+\.[0-9]+\.[0-9]+'
if (($# > 0)); then
  tag=$1
  if [[ ! ${tag} =~ ^v(${semver})(-[0-9A-Za-z.-]+)?$ ]]; then
    die "tag ${tag} が v<版> か v<版>-<pre-release> の形でない (v0.1.0・v0.1.0-rc.1 など)"
  fi
  version=${BASH_REMATCH[1]}
else
  version=$(awk '/^## / { print $2; exit }' "${changelog}")
  if [[ ! ${version} =~ ^${semver}$ ]]; then
    die "CHANGELOG.md のいちばん上の節の見出しが「## <版> — <日付>」の形でない (版: '${version}')"
  fi
fi

# 見出しの次の行から次の "## " の前まで。前後の空行は除く。版は文字列で比べる
section=$(awk -v version="${version}" '
  /^## / { if (found) exit; found = ($2 "" == version ""); next }
  found { line[++n] = $0; if ($0 ~ /[^ \t]/) { if (!first) first = n; last = n } }
  END { for (i = first; first && i <= last; i++) print line[i] }
' "${changelog}")
if [[ -z ${section} ]]; then
  die "CHANGELOG.md に「## ${version} — <日付>」の節が無いか、空"
fi

printf '## 変わったこと\n\n%s\n\n' "${section}"
cat <<'EOF'
## asset

- `cc-pages-windows-amd64.zip`・`cc-pages-windows-arm64.zip`: Windows の `cc-pages.exe` (x64 と Arm64)。zip の直下に `cc-pages.exe` だけが入る。
- `.sha256`: zip ごとの SHA-256。中身は `<16 進>  <zip の名前>` の 1 行。
- 入れ方と SHA-256 の確かめ方は [README の「Windows で使う」](https://github.com/pollenjp/cc-pages#windows-で使う)。Linux・macOS は Go で build する (README の「使い方」)。
EOF
