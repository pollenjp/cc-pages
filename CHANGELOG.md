# 変更履歴

利用者に効く変わり方を、版ごとに新しい順に書く。Release の本文は、その版の節から作る
(`.github/scripts/release-notes.sh`)。

- 節の見出しは `## <版> — <日付>` (`## 0.1.0 — 2026-12-09`)。tag は `v<版>`、試しに流す rc は `v<版>-rc.<n>`
- 項目は太字の 1 文で始め、1 項目を 1 行に書く (GitHub の Release の本文は、改行をそのまま改行として出す)

## 0.2.0 — 2026-12-18

- **`cc-pages panel` で会話の panel を書ける。** herdr-app の `pjp-hub-panel` と同じ形の `panel.json` を全置換で書き (`--file`・`--stdin`。`--clear` で消す)、会話のトップページの頭に描く。図は `panel-media/` へ写す。成功すると stdout の最後の行に `/s/<session_id>/` の URL を出し、読めない JSON は何も書かずに終了コード 1。
- **会話のトップページを開いたタブが、自動で読み直す。** panel・状況・ページ・リンクが変わると、serve が SSE (`/_/events/<dir>`) で知らせ、ページの中身だけを差し替える (スクロールと、手で開け閉めした節を保つ)。この版の serve に上げ直してから効く。
- **`/s/<session_id>/` で会話がまだ無いときのページが、5 秒ごとに読み直す。** 先にタブを開いておいても、会話が書かれるとそのトップページへ移る。

## 0.1.1 — 2026-12-09

- **Windows でも lock する。** 同じ会話への `cc-pages link` が同時に来ても、片方の書き込みが消えず、会話のディレクトリも割れない (`LockFileEx`)。
- **arm64 の exe の build 情報に `+dirty` が付かない。** Release の zip を作るとき、先に作った amd64 の zip が作業ツリーに残ったまま arm64 を build していた (`--version` の版は変わらない)。

## 0.1.0 — 2026-12-09

- **最初の Release。** Windows の `cc-pages.exe` を zip で配る (`cc-pages-windows-amd64.zip`・`cc-pages-windows-arm64.zip` と、それぞれの `.sha256`)。Linux・macOS はこれまでどおり Go で build する。
- **`cc-pages --version` (`cc-pages version`) で版を出す。** Release の exe は tag の版 (`cc-pages v0.1.0`) を出す。ほかの build は Go が残した版 (git の clone なら commit から作った版) か、`dev` を出す。
- **Windows では、ファイルの置き換えを試し直す。** `links.json`・`session.json` を置き換えるとき、serve の走査などが開いている間は 2 秒まで試し直す。
- **Windows の既知の制限。** 同じ会話への `cc-pages link` が同時に来ると、片方の書き込みが消えうる (Windows ではまだ lock しない)。
- **ここまでの機能を含む。** ページを作る `new`、web で読む `serve`、会話の状況を書く `status`、会話にリンクを残す `link`、session id から会話のページへ送る `/s/<session_id>/`。
