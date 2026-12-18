# cc-pages

Claude Code の長い応答を HTML としてローカルに残し、web で読むための Go 製ツール。
ターミナルの stdout には結論 1 行とリンクだけを返す。

## 使い方

Windows では Go を入れずに、Release の exe を使う (「Windows で使う」)。

    go build -o cc-pages .
    ln -s "$PWD/cc-pages" ~/bin/cc-pages

    cc-pages serve            # 127.0.0.1:7777 で待ち受ける
    cc-pages new --session "$CLAUDE_CODE_SESSION_ID" --title "調べたこと"

`new` が返す `dir` に `index.html`（`<body>` の中身に相当するフラグメント）を書き、
`url` をブラウザで開く。

`cc-pages --version` (`cc-pages version`) は `cc-pages <版>` を 1 行で出す。Release の exe は
tag の版 (`cc-pages v0.1.0`) を、git の clone で build したものは commit から作った版
(`v0.0.0-<日時>-<commit の先頭>`。手元の変更があれば `+dirty` が付く) を出す。

    cc-pages status --session "$CLAUDE_CODE_SESSION_ID" \
      --now "調査が終わり案 A で合意" --next "spec を commit する"

`status` はセッション直下の `status.json` を丸ごと書き換え（全置換）、セッションの
ページ一覧 `/p/<session>/` の上に「現在の状況」「次やること」として出す。`--now` と
`--next` は繰り返し指定でき、どちらか 1 つは要る。ページより先に打ってもよい。
`status.json` が無いセッションは「状況はまだ書かれていません。」と出る。

    cc-pages link --session "$CLAUDE_CODE_SESSION_ID" \
      --url https://github.com/o/r/pull/12 --label 'r#12' --group PR

`link` は会話にリンクを残し、セッションのページ一覧 `/p/<session>/` の「ページ」の下に
「リンク」の節として組 (`--group`) ごとに並べる。Claude Code の footer のバッジは 5 個まで
なので、長い会話では前に出た PR やページを footer から辿れなくなる。それをこちらに全部残す。
呼ぶ側 (Claude Code の Stop hook など) は `--stdin` で JSON Lines (1 行 1 件) をまとめて渡す。

    printf '%s\n' '{"url": "https://github.com/o/r/pull/12", "label": "r#12", "group": "PR", "source": "assistant", "at": "2026-11-11T15:06:01Z"}' \
      | cc-pages link --session "$CLAUDE_CODE_SESSION_ID" --stdin

| キー | 要るか | 意味 |
| --- | --- | --- |
| `url` | 必須 | http か https の絶対 URL。2048 字まで |
| `label` | 任意 | 表示の文字。無ければ URL を出す。200 字で切る |
| `group` | 任意 | 組の名前。無ければ `その他`。50 字で切る |
| `source` | 任意 | `assistant` (応答の文に出た) か `tool` (tool の出力に出た)。無ければ `assistant`。`tool` だけのリンクは節の最後に畳む |
| `at` | 任意 | そのリンクが出た時刻 (RFC 3339)。無ければ今 |

flag で渡すときは、同じ意味の `--url`・`--label`・`--group`・`--source`・`--at` で 1 件を渡す。
成功すると `{"url": "<会話のトップページ>", "added": 3, "updated": 5, "skipped": 0}` を 1 行で出す。
`added` は足した URL の数、`updated` は前からあった URL のうち時刻か出どころが変わった数、
`skipped` は捨てた件数。読めない行は理由を stderr に 1 行ずつ出して捨て、ほかの行は残す。
空の行は件に数えない (捨てた件にも数えない)。flag の 1 件を捨てるとき・session id や
flag の誤り・ファイルの読み書きの失敗は終了コード 1 で、stdout には何も出さない。

1 行は 64 KiB まで (超えた行は捨てて `skipped` に数える)。1 回の入力は 16 MiB まで
(超えた分は読まない)。呼ぶ側は 1 回に渡す量を 16 MiB より十分小さく分けて打つ
(目安は 1 回 1 MiB まで)。上限で読むのをやめると、呼ぶ側は書き込みの途中で EPIPE を受ける。

同じ URL は 1 件にまとめる。最初の時刻は早い方、最後の時刻は遅い方、出どころは和を残し、
label と group は最初に入ったものを残す。`at` を渡した件は、同じ入力を何度渡しても
結果は変わらない (`at` の無い件は渡すたびに今の時刻が入り、最後の時刻が進む)。
1 つの会話に残すのは 5000 件まで。残す件が 0 (空の入力・全部捨てた) なら、会話の
ディレクトリを作らず何も書かずに終了コード 0 で、`url` は会話のディレクトリがあれば
`/p/<dir>/`、無ければ `/s/<session_id>/` になる。足したら、動いている serve にその会話だけを
読み直させる (応答は待たない)。リンクはセッション直下の `links.json` に残る。

`/s/<session_id>/` は、session id から会話のトップページへ 302 で送る。会話のディレクトリ名
(`<日付>-<session id の先頭>`) を知らなくても開けるので、status line などからのリンクに使う。
まだ何も書いていない会話は 404 で「この会話のページ・リンクはまだありません」と出し、5 秒ごとに
読み直す (会話が書かれると、開いたままのタブがそのトップページへ移る)。

    cc-pages panel --session "$CLAUDE_CODE_SESSION_ID" --file ./panel.json
    cc-pages panel --session "$CLAUDE_CODE_SESSION_ID" --stdin --base-dir ./figs < panel.json
    cc-pages panel --session "$CLAUDE_CODE_SESSION_ID" --clear

`panel` は会話の panel を全置換で書き、会話のトップページの頭 (状況の前) に描く。形は
herdr-app の mod `pjp-hub-panel` の `panel.json` と同じ (`version`・`title`・`updated`・
`questions`・`sections`) で、cc-pages は読むだけで描く。herdr-app の無い所 (Orca のハブなど) で、
会話のトップページをブラウザのタブで横に開いておき、ハブの会話が毎ターン書き換える使い方を
想定している。

- 描く節の type は `work` (チケット・進み具合・PR の木)・`qa`・`memo`・`markdown`・`image`
  (`marks` の点滅する枠・流れる点・行き来する点・字も重ねる)・`flow`・`tickets`・`prs`。
  `collapsed` か `done` の節は畳んで出す。知らない type の節は、題と中身の JSON を畳んで出す
- 押して返す仕組み (問いの送信・段の `answer` と `choices`・節の ×) は持たない。問いは選択肢を
  並べるだけで、段の answer はユーザーの番の印 (👤) とポインタを載せたときの字になる
- markdown (markdown の節の `text`・問いの `body`・Q&A の `a`・メモの `detail`) は、段落・見出し・
  箇条書き・コードの囲み・太字・取り消し線・code の span・リンクを描く。HTML は字のまま出し、
  リンクにするのは http と https の URL だけ
- 図 (image の節の `src` と、絵だけの行 `![説明](パス)` のミニ絵) はファイルのパスで書く。相対パスは
  `--file` の panel.json のディレクトリ (`--stdin` では `--base-dir`、無ければ cwd) から読む。
  `panel` が会話のディレクトリの `panel-media/` へ写し (svg・png・jpg・jpeg・gif・webp、16 MiB まで)、
  panel.json の中のパスを写した先に書き換える。写せない図は理由を stderr に出し、panel は書く
- 成功すると stdout の最後の行に会話のトップの URL (`/s/<session_id>/`) を出す。JSON が読めない・
  オブジェクトでない・flag の誤りは、何も書かずに終了コード 1 (前の panel が残る)。`--clear` は
  panel を消す
- panel はセッション直下の `panel.json` と `panel-media/` に残る

会話のトップページを開いたタブは、panel・状況・ページの一覧・リンクが変わると自分で読み直す。
serve の `/_/events/<dir>` (Server-Sent Events) が会話の版を送り、ページの `live.js` が版の
変わり目でページの中身だけを差し替える (スクロールの位置と、手で開け閉めした節を保つ)。
`new`・`status`・`link`・`panel` は書いたら serve に知らせるので、すぐ変わる。手でファイルを
書き換えたときは、定期走査 (既定 60 秒) か「再読み込み」で拾う。serve を上げ直すと、タブは
つなぎ直して追いつく。

`--mode standalone` を付けると `index.html` を完全な HTML 文書として扱い、
ページの URL でそのまま返す（共通 CSS もナビも被せない）。その文書にだけ
インライン `<script>` を許す CSP を返すので、JS が要るページはこちらへ逃がす。
外部オリジンは fragment と同じく止まったまま。戻りはブラウザの戻る、または
文書側から `../`（そのセッションのページ一覧）へのリンクで。

ヘッダの「全幅にする」で本文枠（既定 52rem）を画面いっぱいに広げられる。横に広い図を
原寸で見たいとき用。状態はブラウザに残るので全ページ共通、再読み込みしても保つ。
standalone は元から幅自由なので対象外。

本文の画像はクリックで拡大できる。`assets/` の `<img>` も、フラグメントに直接書いた
inline SVG も対象。最初は画面に収まる大きさで開き、もう一度クリックすると原寸になり、
はみ出す分はドラッグで動かせる。overlay の「別タブで開く」で画像だけを単体で開ける
（inline SVG はその場で組み立てた `blob:`）。Ctrl / ⌘ + クリックと中クリックは overlay を
挟まず直接別タブへ。既に `<a>` で包んである画像は、書き手の意図を優先して対象外。

フラグメントの `<pre class="diff">` は、行頭の `+` / `-` / `@@` を見て 1 行ずつ
色を付けて返す。diff は生のまま貼ればよく、`<span>` を自分で巻く必要はない。

## Claude Code に使わせる

この repo は Claude Code の plugin の marketplace も兼ねる。plugin `cc-pages` を入れると、
skill `cc-page` が長い応答をページに書き出し、ターミナルには短い箇条書きとリンクだけを返す。

    /plugin install cc-pages --marketplace pollenjp/cc-pages

この 1 行で入るのは Claude Code 2.1.275 以降。それより古い版では、marketplace の追加と
install を分ける。シェルからは `claude plugin marketplace add pollenjp/cc-pages` と
`claude plugin install cc-pages@cc-pages` の 2 つ。

    /plugin marketplace add pollenjp/cc-pages
    /plugin install cc-pages@cc-pages

skill は依頼の中身を見て自分で動く。明示して呼ぶときは `/cc-pages:cc-page`。
`cc-pages` の binary が PATH に無いあいだは、ページを作らずにターミナルで答える。

自前の marketplace は自動更新が既定で off なので、更新は手で取りに行く。効くのは
`/reload-plugins` か再起動のあと。

    claude plugin marketplace update cc-pages
    claude plugin update cc-pages@cc-pages

skill は main を追うので、binary も pull して build し直す (Windows は新しい Release の exe に
入れ替える)。binary の方が古いと、skill はページを作らずに答え、新しくするよう 1 行添える。

skill は図を多めに描くよう指示している。図を描く skill を一緒に入れておくと、描ける図の
種類が増える。PlantUML や draw.io で図を SVG に焼く skill、数値をグラフにする skill、
1 手ずつ送れる図を作る skill などが合う。無ければ inline SVG で描く。

自分用に直したいときは、`plugins/cc-pages/skills/cc-page/` を `~/.claude/skills/<名前>/` に
写し、`SKILL.md` の `name` もその名前に変えて、plugin は外す
(`claude plugin uninstall cc-pages@cc-pages`)。両方を残すと、同じ場面で 2 つが起動する。

skill を直すときは、`claude --plugin-dir ./plugins/cc-pages` で 1 セッションだけ読み込んで
試せる。検査は repo 直下と plugin のディレクトリの 2 か所で流す。marketplace の検査は
skill のファイルを開かないため。CI (`.github/workflows/plugin.yml`) も同じ 2 つを流す。

    claude plugin validate .
    claude plugin validate plugins/cc-pages

CLI の flag・サブコマンドや fragment のクラスを変えるときは、同じ PR で skill も直す。
`skill_test.go` が、skill のコマンド例の flag と「使えるクラス」の表を、CLI と CSS に
突き合わせる。skill が新しい flag を使い始めたら、Windows の利用者のために Release も出す
(「リリース」)。出すまでは、Windows の skill はページを作らずに答える。

## Windows で使う

Windows では Go を入れずに、GitHub の [Release](https://github.com/pollenjp/cc-pages/releases)
にある exe を使う。

1. CPU に合う zip と、その `.sha256` を落とす。x64 の PC は `cc-pages-windows-amd64.zip`、
   Arm の PC は `cc-pages-windows-arm64.zip`。zip の中は `cc-pages.exe` だけ
2. PowerShell で SHA-256 を確かめる。`.sha256` は `<16 進>  <zip の名前>` の 1 行で、
   合わなければ止まる

       $zip = 'cc-pages-windows-amd64.zip'
       $want = (Get-Content "$zip.sha256" -Raw).Split(' ')[0]
       if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne $want) { throw "SHA-256 が合わない: $zip" }

3. 展開して、置いたディレクトリを user の PATH に足す。PATH は新しく開いたターミナルから効く

       $dir = "$env:LOCALAPPDATA\Programs\cc-pages"
       Expand-Archive $zip -DestinationPath $dir -Force
       $path = [Environment]::GetEnvironmentVariable('Path', 'User')
       if (($path -split ';') -notcontains $dir) {
           [Environment]::SetEnvironmentVariable('Path', "$path;$dir", 'User')
       }

4. `cc-pages --version` で版を確かめ、`cc-pages serve` で待ち受ける。serve は起こした
   ターミナルを閉じると止まるので、ログオン時から動かすならタスク スケジューラなどに登録する

設定ファイルとデータの置き場所は Linux と同じく、ホーム (`%USERPROFILE%`) の下になる
(「設定」の `~` が `%USERPROFILE%`)。port を変えるなら
`%USERPROFILE%\.config\cc-pages\config.toml` に `addr` を書く。

    addr = "127.0.0.1:7777"

データ root (`root`) のように Windows のパスを書くときは、一重引用符で囲む (TOML の
二重引用符の中では `\` が escape になる)。

    root = 'D:\cc-pages'

新しい版を入れるときは、`cc-pages serve` を止めてから `cc-pages.exe` を置き換える
(動いている exe は上書きできない)。Claude Code の plugin の入れ方は Linux と同じ
(「Claude Code に使わせる」)。

同じ会話に `cc-pages link` が同時に来ても、Linux・macOS と同じく lock を取って 1 つずつ
書く (`LockFileEx`)。Windows の exe が lock するのは v0.1.1 からで、v0.1.0 の exe では
片方の書き込みが消えうる。

## e2e

`tests/e2e/` に Playwright のテストがある。diff の着色を実ブラウザで検査し、
ライト / ダークのスクリーンショットを撮る。

    cd tests/e2e && npm ci
    nix develop ../.. --command npx playwright test

ブラウザと日本語フォントは `flake.nix` の devShell が供給する。フォントが無いと
検査は通るのにスクリーンショットだけが豆腐になるので、devShell の外では止まる。

CI は公式の playwright image を使うので flake を必要としない
(`.github/workflows/e2e.yml`)。撮った画像と trace は、その run の画面の
Artifacts にある `e2e-artifacts` から取れる (14 日で消える)。

## リリース

Windows の exe は、`v*` の tag を push すると `.github/workflows/release.yml` が Linux から
cross build して zip にし、Windows (x64 と Arm64) の runner で入れて動かしてから、下書きの
Release に載せる。PR と main への push でも build と Windows での確かめまでを流すので、
その run の artifact (`windows-dist`) の zip を Windows で手で試せる。

1. `CHANGELOG.md` に `## <版> — <日付>` の節を足す PR を出し、merge する。Release の本文は
   この節から作り、節が無いと下書きを作らずに止まる
2. main の merge commit に `v<版>-rc.1` の tag を打って push する。pre-release の下書きが
   できるので、asset (zip・`.sha256`・zip の中身・`--version`) を確かめる
3. rc の下書きと tag を消す (`gh release delete v<版>-rc.1 --cleanup-tag --yes` と
   `git tag -d v<版>-rc.1`)
4. 同じ commit に `v<版>` の tag を打って push し、できた下書きを見てから公開する。公開した
   版の zip は `https://github.com/pollenjp/cc-pages/releases/latest/download/<zip の名前>` で落とせる

zip は `gh attestation verify <zip> -R pollenjp/cc-pages` で、この workflow が作ったものかを
確かめられる。

## 設定

| | 既定 | 上書き |
| --- | --- | --- |
| bind | `127.0.0.1:7777` | `CC_PAGES_ADDR` / `~/.config/cc-pages/config.toml` の `addr` |
| データ root | `~/.local/share/cc-pages` | `CC_PAGES_ROOT` / 同 `root` |
| skill がページを書く | 書く | `CC_PAGES_DISABLE` を設定すると書かない。skill だけが見る (binary は見ない) |

`~` はホーム (Windows では `%USERPROFILE%`)。

## まだ無いもの

mermaid の描画、引用のクリップボードコピー、systemd socket activation、
本文全文検索、`cc-pages open` / `ls`。

設計は `claude-skills`（private）の
`docs/superpowers/specs/2026-08-29-cc-pages-design.md` にある。

状況板 (`cc-pages status`) の設計はこの repo の
`docs/superpowers/specs/2026-09-22-session-status-design.md` にある。

plugin と skill (`plugins/cc-pages/`) の設計はこの repo の
`docs/superpowers/specs/2026-10-10-sample-skill-plugin-design.md` にある。

会話のリンク (`cc-pages link`・`/s/<session_id>/`) の設計はこの repo の
`docs/superpowers/specs/2026-11-11-session-links-design.md` にある。
