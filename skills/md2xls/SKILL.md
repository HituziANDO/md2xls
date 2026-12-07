---
name: "md2xls"
description: "md2xlsでMarkdownをExcel（xlsx）に変換する、ExcelをMarkdownに戻す、`{{secret:NAME}}` の秘密値や `.m2x.yml` を扱うときに使う。「設計書をExcelで渡したい」「mdをxlsxに」「Excelをmdに戻して」「convert Markdown to Excel」「md to xlsx」「xlsx to markdown」「secrets check」と頼まれたとき。Markdownを元にしない表計算づくり（データ集計、CSVからの表、既存Excelの編集）には使わない。"
---

# md2xls

Markdownで書いた設計書・仕様書を、書式付きのExcelに変換するGo製CLI（`github.com/HituziANDO/md2xls`）。逆変換（Excel→Markdown）もできる。

## 0. 準備

- `md2xls -v` で入っているか確かめる。なければ `go install github.com/HituziANDO/md2xls@latest`（Go 1.24以上）か、GitHubのReleasesにあるビルド済みバイナリ。入れる前にユーザーに確認する。`go install` の入れ先は `$(go env GOPATH)/bin` なので、そこがPATHに無いと `md2xls` が見つからない。
- `--secrets` や `secrets check` が unknown flag で失敗したら、入っている版が古い。ユーザーに確認して入れ直す。
- `.m2x.yml` はカレントディレクトリのものだけが読まれる（`-c` で指定。指定したファイルが無くても黙って組み込み既定値で動く）。あれば先に読む。`-s` や `-d` を付けても、上書きされるのは入出力先だけで、`secrets`・`sheet_name`・見出し番号・画像などの設定はそのまま効く。
- 設定ファイルが無いときの既定値は、入力 `README.md`、出力 `README.xlsx`。
- 設定を作るなら `md2xls init`（既存の `.m2x.yml` は上書きしない）。

## 1. Markdown → Excel

```sh
md2xls -s docs/spec.md -d output/spec.xlsx        # 1ファイル
md2xls -d design.xlsx cover.md screens.md flow.md  # 複数ファイルを1ブックに（1ファイル=1シート、引数の順）
md2xls                                             # .m2x.yml の設定で実行
```

守ること:
- **`-d` は必ず付ける。** 省くと出力先は `.m2x.yml` の `dst` か `README.xlsx` になり、入力名とは関係ない。出力先に既存ファイルがあると確認なしに上書きされる。
- **オプションは必ずファイル名より前に書く。** Goのflagは最初のファイル名で読むのをやめ、後ろのオプションはファイル名として扱われる。
- `-s` と位置引数は併用できない。どちらかを使うと `.m2x.yml` の `src` は丸ごと置き換わる。
- `-d` にディレクトリを渡すときは末尾に `/` を付ける（最初の入力名＋`.xlsx` になり、無ければ作られる）。`/` が無く拡張子も無いパスは `unsupported workbook file format` で失敗する。
- シート名: 1ファイルなら `sheet_name`（既定 `Sheet1`）。複数なら拡張子なしのファイル名（31文字まで、重複は ` (2)`）。
- 見出しの自動番号（1. / 1.1. … H4まで）が不要なら `--no-heading-number`。元のMarkdownに手で番号を振ってあると二重になるので、どちらかに揃える。

## 2. Excelできれいに出るMarkdownの書き方

対応しているもの:
- ATX見出し（`#`～`######`）、GFMの表（`:---:` などの寄せも可）、コードブロック、引用、入れ子の箇条書き・番号付きリスト、チェックボックス（☐/☑）、水平線、リンク・オートリンク（表の外ではExcelのハイパーリンクになる）、画像（PNG/JPEG/GIF/SVG、`![alt](path)` と `<img>`）。
- 太字・斜体・取り消し線・インラインコードは表の中でもリッチテキストで残る。
- 表のセル内改行は `<br>`。
- HTMLコメントは出力されない。HTML実体参照（`&amp;` など）は文字に戻る。

効かないもの（使わずに書き換える）:
- Setext見出し（`===` / `---` の下線）→ `#` にする。
- 参照リンク `[text][id]` と脚注 `[^1]` → インラインリンクや本文にする。
- バックスラッシュエスケープ（`\*` など）→ 記号をそのまま出したいときはインラインコードで囲む。
- `<img>` 以外のインラインHTML（`<strong>`、`<a>` など）→ Markdown記法にする。
- 表の入れ子。

その他の注意:
- **表のセルのリンクは文字だけが残り、URLはブックに入らない（警告も出ない）。** 残したいURLは表の外に書くか、URLそのものを文字で書く。
- 1行に複数のリンクがあると、セルのハイパーリンクは最初の1つだけ。大事なリンクは1行に1つにする。
- 1行の文字数が `max_num_of_characters_per_line`（既定120）を超える段落は複数行に分かれる。表のセルとコードブロックは分かれない。
- 画像は相対パスで書く。基準は各Markdownファイルの場所。SVGは `rsvg-convert` がPATHに必要。画像が見つからないと既定では警告して飛ばす。

## 3. 秘密の値（パスワード等）

- Markdownには値ではなく `{{secret:NAME}}` を書く（NAMEはASCII英数字と `.` `_` `-`、小文字の `secret` で空白なし）。値はgit外のYAML（入れ子は `.` で連結: `smtp.password`）。
- 変換: `md2xls --secrets secrets.yml -s design.md -d design.xlsx`。値を入れずに共有用を作るなら `--mask-secrets`（`***` になる。`--secrets` と併用不可）。
- `.m2x.yml` に `secrets:` があると、`--secrets` を付けなくても値入りのExcelができる。共有用は必ず `--mask-secrets` で作る。
- 参照しているのに値がない、空、NAMEの書式違反などがあると、Excelは書かれず `FILE:LINE` の一覧で終了する。その一覧を見て直す。
- ただし `{{ secret:x }}`（空白入り）や `{{Secret:x}}`（大文字）は参照とみなされず、`warning: ... is not a secret reference` を出すだけで成功し、その文字のままExcelに入る。この警告が出たら成功扱いにせず直す。
- 記法そのものを文字として見せたいときは `\{{secret:NAME}}` と書く。
- 段落の1行に収まらない長い値はエラーになる。表のセルかコードブロックに移す。
- 画像のパスやaltには参照を書けない。
- 値入りで生成したExcelはコミットしない。値をチャットやログに書き出さない。
- コミット前チェック: `md2xls secrets check --secrets secrets.yml FILE.md ...`（オプションはファイルより前）。**4文字未満の値はこのチェックでも見つからない。**

## 4. Excel → Markdown（逆変換）

```sh
md2xls reverse -s design.xlsx -d design.md --image-dir images
md2xls reverse --split-sheets -s design.xlsx -d output/design  # 1シート=1ファイル（001_シート名.md）
md2xls reverse --secrets secrets.yml -s design.xlsx -d design.md  # 値を {{secret:NAME}} に戻す
```

- 見出し番号は既定で取り除かれる（残すなら `--no-strip-heading-number`）。
- 画像は既定でカレントディレクトリ直下の `./images` に出る。出力の隣に置くなら `--image-dir` で場所を指定する。画像のaltは失われる。
- 既定では全シートが対象。1シートだけなら `--sheet NAME`。`--all-sheets` が要るのは `.m2x.yml` の `sheet_name` を既定値以外にしているときだけ。
- 1ファイルに出すと、シートごとに `# シート名` の見出しが足される。そのまま再変換すると見出しが増えるので、往復させるなら `--split-sheets` を使う（再変換したシート名は `001_シート名` のように番号付きになる）。
- md2xls以外で作った複数列の帳票では、罫線のない太字だけの単独セルの後に、右の列から始まる内容か図が続くと見出しになる。上の行（空行か見出しまで）に同じ列の値があるか、上の行（空行まで）が見出しから始まらず値が複数ある行を含むときは、表の中のグループ名や小計として表に残る。いちばん左の見出しはH1で、見出しのある列が1つ右になるごとに1段下がる。シート名の `# シート名` を出すとき（複数シートを1ファイルに出すとき）はH2から始まる。
- 図形と矢印はMermaidのフローチャートになる。同じ塗りの続くセルは、コマンドや設定・端末出力らしい内容があるときだけコードブロックになる。コードブロックの言語指定とHTMLコメントは往復で失われる。
- `--secrets` は、値と同じ文字列を参照から来たものでなくても全部置き換える（値が `admin` なら本文の「admin」も変わる）。標準エラーの `secret "NAME": replaced N time(s)` の回数と差分を確かめる。
- 4文字未満の値とExcelで編集された値は戻らず、平文のまま残る。`secrets check` でも見つからないので、`warning: secret "NAME" is shorter than 4 characters and is not replaced` に出た名前の値を、結果から手で探して消す。

## 5. 変換後の確認

`Successfully converted A → B` だけで完了と言わない。標準エラーの `warning:` を読み、できたExcelを逆変換して中身を見る（追加のパッケージは要らない）。

```sh
md2xls reverse -s output/spec.xlsx -d /tmp/m2x-check/spec.md --image-dir /tmp/m2x-check/images
head -60 /tmp/m2x-check/spec.md
```

- シート（`# シート名`）の数と名前、見出しや表の日本語が入力と合っているか。
- 値入りのExcelは中身を表示しない。確かめるなら同じMarkdownを `--mask-secrets` で変換したものを見る。

## このスキルにないこと

フォント、列幅（`column_widths`）、印刷設定（`print`）、画像ポリシー（`images`）、逆変換のコードブロック検出（`reverse.code_blocks`）などの細かい設定は、`md2xls init` が出す `.m2x.yml` のコメントと `md2xls -h` / `md2xls reverse -h` を読んで決める。推測でキーやフラグを作らない。
