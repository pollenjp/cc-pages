# 変更履歴

利用者に効く変わり方を、版ごとに新しい順に書く。Release の本文は、その版の節から作る
(`.github/scripts/release-notes.sh`)。

- 節の見出しは `## <版> — <日付>` (`## 0.1.0 — 2026-12-09`)。tag は `v<版>`、試しに流す rc は `v<版>-rc.<n>`
- 項目は太字の 1 文で始め、1 項目を 1 行に書く (GitHub の Release の本文は、改行をそのまま改行として出す)

## 0.1.1 — 2026-12-09

- **Windows でも lock する。** 同じ会話への `cc-pages link` が同時に来ても、片方の書き込みが消えず、会話のディレクトリも割れない (`LockFileEx`)。
- **arm64 の exe の build 情報に `+dirty` が付かない。** Release の zip を作るとき、先に作った amd64 の zip が作業ツリーに残ったまま arm64 を build していた (`--version` の版は変わらない)。

## 0.1.0 — 2026-12-09

- **最初の Release。** Windows の `cc-pages.exe` を zip で配る (`cc-pages-windows-amd64.zip`・`cc-pages-windows-arm64.zip` と、それぞれの `.sha256`)。Linux・macOS はこれまでどおり Go で build する。
- **`cc-pages --version` (`cc-pages version`) で版を出す。** Release の exe は tag の版 (`cc-pages v0.1.0`) を出す。ほかの build は Go が残した版 (git の clone なら commit から作った版) か、`dev` を出す。
- **Windows では、ファイルの置き換えを試し直す。** `links.json`・`session.json` を置き換えるとき、serve の走査などが開いている間は 2 秒まで試し直す。
- **Windows の既知の制限。** 同じ会話への `cc-pages link` が同時に来ると、片方の書き込みが消えうる (Windows ではまだ lock しない)。
- **ここまでの機能を含む。** ページを作る `new`、web で読む `serve`、会話の状況を書く `status`、会話にリンクを残す `link`、session id から会話のページへ送る `/s/<session_id>/`。
