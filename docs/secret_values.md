# Secret values

Keep passwords and other secrets out of the Markdown: write a reference in the document, keep the value in a YAML file outside git, and md2xls fills it in when it writes Excel.

```markdown
| Item | Value |
| --- | --- |
| SMTP password | {{secret:smtp.password}} |
```

```yaml
# secrets.yml (not committed)
smtp:
  password: 'Example|Pass*word'
```

```sh
md2xls --secrets secrets.yml -s design.md -d design.xlsx
```

Set the values file with `--secrets FILE` or `secrets: FILE` in `.m2x.yml`; the flag takes precedence. md2xls prints names, file names, line numbers, and counts, never a value.

## References

- `{{secret:NAME}}`, where `NAME` uses ASCII letters, digits, `.`, `_`, and `-`. It works in headings, paragraphs, table cells, lists, blockquotes, code blocks, and inline code, several per line.
- Other `{{ ... }}` text, such as `{{ user.name }}`, is left as written.
- `\{{secret:NAME}}` writes the literal text `{{secret:NAME}}`, without the backslash.

## Values file

- One YAML document of strings and nested mappings; a list or a merge key `<<` is an error. Nested keys are joined with `.`: `password` under `smtp` is `smtp.password`.
- Values are used as written (`0123` stays `0123`). Save the file as UTF-8.
- Quote a value that starts with `{`, `!`, `&`, or `*`, or has a space or tab before `#`. Use single quotes: in double quotes, a backslash is an escape (`"CORP\tanaka"` holds a tab).
- Names that no document references are ignored, so one file can serve several documents.

## Output

- Values reach the cells unchanged: `|`, `*`, `_`, `` ` ``, `<`, `&` and the like are not read as Markdown, and a leading `=` is stored as text, not a formula.
- Text next to a reference is read as if the reference were a word, whatever the value contains: the `_` in `{{secret:a}}_{{secret:b}}` is kept and starts no italics.
- Wrapping and column widths use the value. The Markdown with values exists only in memory.
- Paragraphs wrap at spaces and never divide a value, so with bold, italic, or inline code the rows can break elsewhere than with the value typed in. A value longer than `max_num_of_characters_per_line` is an error in a paragraph; put it in a table cell or a code block.
- `--mask-secrets` writes `***` for every reference without reading the values file. It cannot be combined with `--secrets`.
- `md2xls reverse --secrets FILE` turns values back into references. See [Excel to Markdown](./excel_to_markdown.md#secret-values).

## Errors

md2xls lists every affected reference as `FILE:LINE`, writes no Excel file, and exits with a non-zero status when:

- a reference has no value, or no values file is given
- a reference is malformed, such as `{{secret:my name}}`
- a value is empty, including an unquoted `null` or `~`
- Excel cannot store a value unchanged: control characters, text of the form `_xHHHH_`, or text within 100 characters of the 32,767-character cell limit

## Keeping values out of git

- Add the values file to `.gitignore`, and do not commit the generated Excel files: they contain the values.
- Run `md2xls secrets check` from a pre-commit hook. When a checked file contains a value of four or more characters, it prints `FILE:LINE: NAME` for each one and exits with a non-zero status.

```sh
md2xls secrets check [-c CONFIG] [--secrets FILE] FILE.md ...
```

`secrets check` finds a value as written, as `md2xls reverse` writes it (in a table cell, a blockquote, or a diagram label, or without a heading number or list marker taken from its start), and with only `|` escaped, as in a hand-typed table. It misses other rewrites and forms shorter than four characters. If no value has four or more characters, it checks nothing and warns.

## Limits

- Values inside images (PNG, SVG) are not replaced. A reference in a Markdown image's path or alt text is an error.
- Look-alikes such as `{{ secret:NAME }}` or `{{Secret:NAME}}` are left as written, with a warning.
- A document containing U+E000 or U+E001, even as `&#xE000;`, cannot use references or the backslash escape (an error).
- A reference inside an HTML comment still needs a value, although comments are not written to Excel.
- A value cannot directly follow a backslash, which makes the reference literal; md2xls warns when `\{{secret:` follows a letter, a digit, a reference, or one of `\` `.` `:` `_` `-` `$`. For a Windows domain followed by a secret user name, put the backslash inside the value, in single quotes.
