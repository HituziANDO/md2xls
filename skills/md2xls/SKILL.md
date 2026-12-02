---
name: "md2xls"
description: "Markdownをmd2xlsでExcel（xlsx）に変換する、またはExcelをMarkdownに戻すときに使う。「設計書をExcelで渡したい」「mdをxlsxに」「Excelをmdに戻して」と頼まれたとき。"
---

# md2xls

Markdownで書いた設計書・仕様書を、書式付きのExcelに変換するGo製CLI（`github.com/HituziANDO/md2xls`）。逆変換（Excel→Markdown）もできる。

## 0. 準備

- `md2xls -v` で入っているか確かめる。なければ `go install github.com/HituziANDO/md2xls@latest`（Go 1.24以上）。入れる前にユーザーに確認する。
- 作業ディレクトリに `.m2x.yml` があれば先に読む。`src`・`dst`・`secrets`・フォントなどの既定値はそこにある。無ければ組み込み既定値（入力 `README.md`、出力 `README.xlsx`）で動く。
- 設定を作るなら `md2xls init`（既存の `.m2x.yml` は上書きしない）。

## 1. Markdown → Excel

```sh
md2xls -s docs/spec.md -d output/spec.xlsx        # 1ファイル
md2xls -d design.xlsx cover.md screens.md flow.md  # 複数ファイルを1ブックに（1ファイル=1シート）
md2xls                                             # .m2x.yml の設定で実行
```

守ること:
- **オプションは必ずファイル名より前に書く。** Goのflagは最初のファイル名で読むのをやめる。
- `-s` と位置引数は併用できない。どちらかを使うと `.m2x.yml` の `src` は丸ごと置き換わる。
- `-d` にディレクトリ（末尾 `/` でも可）を渡すと、最初の入力名＋`.xlsx` になる。
- シート名: 1ファイルなら `sheet_name`（既定 `Sheet1`）。複数なら拡張子なしのファイル名（31文字まで、重複は ` (2)`）。シートの並びを決めたいときは引数の順に並べる。
- 見出しの自動番号（1. / 1.1. … H4まで）が不要なら `--no-heading-number`。元のMarkdownに手で番号を振ってあると二重になるので、どちらかに揃える。

## 2. Excelできれいに出るMarkdownの書き方

対応しているもの:
- ATX見出し（`#`～`######`）、GFMの表（`:---:` などの寄せも可）、コードブロック、引用、入れ子の箇条書き・番号付きリスト、チェックボックス（☐/☑）、水平線、リンク・オートリンク（Excelのハイパーリンクになる）、画像（PNG/JPEG/GIF/SVG、`![alt](path)` と `<img>`）。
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
- 1行の文字数が `max_num_of_characters_per_line`（既定120）を超える段落は複数行に分かれる。表のセルとコードブロックは分かれない。
- 1行に複数のリンクがあると、セルのハイパーリンクは最初の1つだけ。大事なリンクは1行に1つにする。
- 画像の相対パスは各Markdownファイルの場所が基準。SVGは `rsvg-convert` がPATHに必要。画像が見つからないと既定では警告して飛ばすので、標準エラーの警告を必ず読む。

## 3. 秘密の値（パスワード等）

- Markdownには値ではなく `{{secret:NAME}}` を書く（NAMEはASCII英数字と `.` `_` `-`、小文字の `secret` で空白なし）。値はgit外のYAML（入れ子は `.` で連結: `smtp.password`）。
- 変換: `md2xls --secrets secrets.yml -s design.md -d design.xlsx`。値を入れずに共有用を作るなら `--mask-secrets`（`***` になる。`--secrets` と併用不可）。
- 参照しているのに値がない、空、書式違反などが1つでもあると、Excelは書かれず `FILE:LINE` の一覧で終了する。その一覧を見て直す。
- 段落の1行に収まらない長い値はエラーになる。表のセルかコードブロックに移す。
- 画像のパスやaltには参照を書けない。
- 値入りで生成したExcelはコミットしない。値をチャットやログに書き出さない。
- コミット前チェック: `md2xls secrets check --secrets secrets.yml FILE.md ...`（オプションはファイルより前）。

## 4. Excel → Markdown（逆変換）

```sh
md2xls reverse -s design.xlsx -d design.md
md2xls reverse --split-sheets --all-sheets -s design.xlsx -d output/design  # 1シート=1ファイル（001_シート名.md）
md2xls reverse --secrets secrets.yml -s design.xlsx -d design.md          # 値を {{secret:NAME}} に戻す
```

- 見出し番号は既定で取り除かれる（残すなら `--no-strip-heading-number`）。画像は既定で `./images` に出る（`--image-dir`）。
- 図形と矢印はMermaidのフローチャートに、同じ塗りの続くセルはコードブロックになる。コードブロックの言語指定とHTMLコメントは往復で失われる。
- `--secrets` で戻したものも、4文字未満の値やExcelで編集された値は戻らない。結果に必ず `md2xls secrets check` をかける。

## 5. 変換後の確認

成功すると `Successfully converted A → B` が出る。それだけで完了と言わず、標準エラーの `warning:` を読んだうえで中身を開いて確かめる。

```sh
python3 -c "import openpyxl,sys; wb=openpyxl.load_workbook(sys.argv[1]); [print(ws.title, ws.max_row, ws.max_column) for ws in wb]" output.xlsx
```

- シート数とシート名が入力と合っているか。
- 見出しや表の先頭数セルに日本語が正しく入っているか。
- 画像の警告が出ていないか。

## このスキルにないこと

フォント、列幅（`column_widths`）、印刷設定（`print`）、画像ポリシー（`images`）、逆変換のコードブロック検出などの細かい設定は、`md2xls init` が出す `.m2x.yml` のコメントと `md2xls -h` / `md2xls reverse -h` を読んで決める。推測でキーやフラグを作らない。