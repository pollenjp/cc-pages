# 会話の panel (`cc-pages panel`)

会話のトップページ (`/p/<session>/`、入口は `/s/<session_id>/`) の頭に、panel の節を出せる。
herdr-app の mod `pjp-hub-panel` と同じ形の `panel.json` (問い・進み具合の木・Q&A・メモ・図・説明) を
書くと、cc-pages がそれを描く。ハブの会話が毎ターン書き換え、ユーザーはそのページをブラウザのタブ
(Orca の内部ブラウザなど) で横に開いておく。開いたタブは、panel・状況・ページ・リンクが変わると
自分で読み直す (再読み込みを押さなくてよい)。

ページを書く手順 (この skill の 1〜4) とは別のもの。cc-page の skill は panel を書かない。書くのは
panel を使うと決めた会話 (ハブ) の手順。

## 書く・消す

```sh
cc-pages panel --session "$CLAUDE_CODE_SESSION_ID" --file ./panel.json
cat panel.json | cc-pages panel --session "$CLAUDE_CODE_SESSION_ID" --stdin --base-dir ./figs
cc-pages panel --session "$CLAUDE_CODE_SESSION_ID" --clear
```

- **全置換。** 前の panel は残らない。まだ出したい節も含めて全部書く
- 成功すると stdout の最後の行に会話のトップの URL (`http://localhost:7777/s/<session_id>/`) を出す。
  会話のディレクトリが無ければ作る (ページより先に panel だけ書いてよい)
- JSON が読めない・オブジェクトでなければ、何も書かずに終了コード 1 (前の panel が残る)
- `--clear` は panel を消す (会話が無い・panel が無ければ何もしない)

## 図

- image の節の `src` と、markdown の文・Q&A の答え (`a`)・メモの詳細 (`detail`) の絵だけの行
  (`![説明](パス)`) は、ファイルのパスで書く。相対パスは `--file` の panel.json のディレクトリ
  (`--stdin` では `--base-dir`、無ければ cwd) から読む。絶対パスも書ける
- cc-pages は図を会話のディレクトリの `panel-media/` へ写し、panel.json の中のパスを写した先に
  書き換える。名前は中身から作るので、同じ名前のまま描き直した図も新しく出る
- 写すのは svg・png・jpg・jpeg・gif・webp だけ (16 MiB まで)。写せない図は理由を stderr に出し、
  panel は書く (終了コード 0)。ページにはその場所に「図を出せない」と出る
- http(s) の URL の図は写さず、出せない (ページはほかのオリジンを読まない)

## 描くもの・描かないもの

形は `pjp-hub-panel` の panel.json と同じ (`version`・`title`・`updated`・`questions`・`sections`)。
節の type は `work` (進み具合の木)・`qa`・`memo`・`markdown`・`image` (marks の点滅・流れる点・字も重ねる)・
`flow`・`tickets`・`prs` を描く。`collapsed` と `done` の節は畳んで出す。

- 押して返す仕組みは無い。問いは選択肢を並べるだけで、答えは端末に打つ。段の `answer`・
  `choices` は、ユーザーの番の印 (👤) と、ポインタを載せたときの字になる。節の × も無い
- 知らない type の節は、題と中身の JSON を畳んで出す (捨てない)
- markdown は段落・見出し・箇条書き (入れ子・番号)・コードの囲み・太字・取り消し線・code の span・
  リンクを描く。HTML は字のまま出す。リンクにするのは http と https の URL だけ (新しいタブで開く)
- ユーザーが手で開け閉めした節・行は、読み直した後もその形を保つ (そのタブの間だけ)
