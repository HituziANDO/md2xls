package main

import (
	"flag"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/HituziANDO/md2xls/internal/config"
	"github.com/HituziANDO/md2xls/internal/parser"
	"github.com/HituziANDO/md2xls/internal/reader"
	"github.com/HituziANDO/md2xls/internal/renderer"
	"github.com/HituziANDO/md2xls/internal/secrets"
	"github.com/HituziANDO/md2xls/internal/writer"
	"github.com/xuri/excelize/v2"
)

// Set by goreleaser via ldflags.
var version = "1.6.1"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// Handle subcommands before flag parsing
	if len(os.Args) > 1 && os.Args[1] == "init" {
		return runInit()
	}
	if len(os.Args) > 1 && os.Args[1] == "reverse" {
		return runReverse(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "secrets" {
		return runSecrets(os.Args[2:])
	}

	return runForward(os.Args[1:])
}

func runForward(args []string) error {
	fs := flag.NewFlagSet("md2xls", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: md2xls [options] [file.md ...]")
		fs.PrintDefaults()
	}

	var (
		cfgPath         string
		src             string
		dst             string
		showVer         bool
		noHeadingNumber bool
		secretsPath     string
		maskSecrets     bool
	)

	fs.StringVar(&cfgPath, "config", ".m2x.yml", "path to configuration file")
	fs.StringVar(&cfgPath, "c", ".m2x.yml", "path to configuration file (shorthand)")
	fs.StringVar(&src, "src", "", "input Markdown file (overrides config)")
	fs.StringVar(&src, "s", "", "input Markdown file (shorthand)")
	fs.StringVar(&dst, "dst", "", "output Excel file or directory (overrides config)")
	fs.StringVar(&dst, "d", "", "output Excel file or directory (shorthand)")
	fs.BoolVar(&showVer, "version", false, "show version")
	fs.BoolVar(&showVer, "v", false, "show version (shorthand)")
	fs.BoolVar(&noHeadingNumber, "no-heading-number", false, "disable heading numbering (1., 1.1., 1.1.1.)")
	fs.StringVar(&secretsPath, "secrets", "", "YAML file with the values for {{secret:NAME}} (overrides config)")
	fs.BoolVar(&maskSecrets, "mask-secrets", false, "write *** for every {{secret:NAME}} without reading the secrets file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if showVer {
		fmt.Printf("md2xls %s\n", version)
		return nil
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// CLI flags override config values
	if fs.NArg() > 0 && src != "" {
		return fmt.Errorf("use either -s/--src or positional Markdown paths")
	}
	if fs.NArg() > 0 {
		cfg.Sources = fs.Args()
	} else if src != "" {
		cfg.Sources = []string{src}
	}
	if dst != "" {
		cfg.Dst = dst
	}
	if noHeadingNumber {
		cfg.HeadingNumber = false
	}
	if maskSecrets && secretsPath != "" {
		return fmt.Errorf("--mask-secrets and --secrets cannot be combined")
	}
	if secretsPath != "" {
		cfg.Secrets = secretsPath
	}

	cfg.Dst, err = excelOutputPath(cfg.Sources[0], cfg.Dst)
	if err != nil {
		return err
	}

	documents, err := parseSources(cfg, maskSecrets)
	if err != nil {
		return err
	}
	var sheets []renderer.Sheet
	var names []string
	for i, source := range cfg.Sources {
		name := cfg.SheetName
		if len(cfg.Sources) > 1 {
			name = worksheetName(source, names)
			names = append(names, name)
		}
		sheets = append(sheets, renderer.Sheet{Name: name, Source: source, Components: documents[i]})
	}
	if err := renderer.New(cfg).RenderSheets(sheets); err != nil {
		return fmt.Errorf("render: %w", err)
	}

	fmt.Printf("Successfully converted %s → %s\n", strings.Join(cfg.Sources, ", "), cfg.Dst)
	return nil
}

// parseSources parses every source and fills in its {{secret:NAME}}
// references. The values are substituted into the parsed components rather
// than into the Markdown text, so a value is never read as Markdown syntax
// and no Markdown with values exists outside this process's memory.
// Nothing is rendered unless every reference in every source resolves.
func parseSources(cfg config.Config, mask bool) ([][]parser.Component, error) {
	type document struct {
		source    string
		protected string
		refs      []secrets.Ref
	}
	documents := make([]document, len(cfg.Sources))
	var problems []string
	hasRefs := false
	for i, source := range cfg.Sources {
		data, err := os.ReadFile(source)
		if err != nil {
			return nil, fmt.Errorf("read source file %q: %w", source, err)
		}
		protected, refs, malformed, err := secrets.Protect(string(data))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", source, err)
		}
		for _, line := range secrets.LookAlikes(string(data)) {
			fmt.Fprintf(os.Stderr, "warning: %s:%d: text such as \"{{ secret:\" is not a secret reference and is left as written; a reference is {{secret:NAME}}, in lower case and without spaces\n", source, line)
		}
		for _, line := range secrets.EscapedAfterText(string(data)) {
			fmt.Fprintf(os.Stderr, "warning: %s:%d: \"\\{{secret:\" directly after other text is literal text, not a reference; to fill in a value after a backslash, put the backslash in the value\n", source, line)
		}
		for _, line := range malformed {
			problems = append(problems, fmt.Sprintf("%s:%d: malformed secret reference (expected {{secret:NAME}} with ASCII letters, digits, '.', '_' or '-')", source, line))
		}
		documents[i] = document{string(data), protected, refs}
		hasRefs = hasRefs || len(refs) > 0
	}

	value := func(string) string { return secrets.Mask }
	if hasRefs && !mask {
		store := &secrets.Store{}
		if cfg.Secrets != "" {
			var err error
			if store, err = secrets.Load(cfg.Secrets); err != nil {
				return nil, err
			}
		}
		for i, doc := range documents {
			for _, ref := range doc.refs {
				v, ok := store.Value(ref.Name)
				switch {
				case !ok:
					problems = append(problems, fmt.Sprintf("%s:%d: undefined secret %q", cfg.Sources[i], ref.Line, ref.Name))
				case v == "":
					problems = append(problems, fmt.Sprintf("%s:%d: secret %q has an empty value", cfg.Sources[i], ref.Line, ref.Name))
				case len(utf16.Encode([]rune(v))) > excelize.TotalCellChars:
					problems = append(problems, fmt.Sprintf("%s:%d: secret %q is longer than the %d characters an Excel cell can hold", cfg.Sources[i], ref.Line, ref.Name, excelize.TotalCellChars))
				case !secrets.Storable(v):
					problems = append(problems, fmt.Sprintf("%s:%d: secret %q contains characters that Excel cannot store unchanged (control characters or _xHHHH_)", cfg.Sources[i], ref.Line, ref.Name))
				}
			}
		}
		if cfg.Secrets == "" {
			problems = append(problems, "no secrets file is given: use --secrets FILE, or secrets in the configuration file")
		}
		value = func(name string) string {
			v, _ := store.Value(name)
			return v
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("secret references cannot be resolved:\n  %s", strings.Join(problems, "\n  "))
	}

	result := make([][]parser.Component, len(documents))
	for i, doc := range documents {
		components := parser.Parse(doc.protected)
		if doc.protected == doc.source {
			result[i] = components
			continue
		}
		names := make([][]string, len(components)) // names referenced by each component
		for j, comp := range components {
			names[j] = secrets.NamesIn(comp, doc.refs)
		}
		if lines := secrets.Expand(components, doc.refs, value); len(lines) > 0 {
			for _, line := range lines {
				problems = append(problems, fmt.Sprintf("%s:%d: secret references are not supported in images", cfg.Sources[i], line))
			}
			continue
		}
		for j, comp := range components {
			// Text without values keeps the behaviour of documents without references.
			if len(names[j]) > 0 && longestCell(comp, cfg.MaxNumOfCharactersPerLine)+cellPrefixAllowance > excelize.TotalCellChars {
				problems = append(problems, fmt.Sprintf("%s:%d: the text with its secret values is longer than %d characters (the %d an Excel cell can hold, less %d kept for a heading number or a list marker)",
					cfg.Sources[i], lineOf(comp), excelize.TotalCellChars-cellPrefixAllowance, excelize.TotalCellChars, cellPrefixAllowance))
			}
			rows, tooLong := wrapAroundValues(comp, names[j], value, cfg.MaxNumOfCharactersPerLine)
			for _, name := range tooLong {
				problems = append(problems, fmt.Sprintf("%s:%d: secret %q does not fit in a paragraph row of max_num_of_characters_per_line (%d), alone or with the occurrences of values that overlap it; put it in a table cell or a code block",
					cfg.Sources[i], lineOf(comp), name, cfg.MaxNumOfCharactersPerLine))
			}
			result[i] = append(result[i], rows...)
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("secret values cannot be written:\n  %s", strings.Join(problems, "\n  "))
	}
	return result, nil
}

// longestCell returns the length, in the UTF-16 units Excel counts, of the
// longest text that the component puts in one cell. A paragraph is wrapped
// into rows of maxChars characters, each of at most two units.
func longestCell(comp parser.Component, maxChars int) int {
	longest := secrets.LongestText(comp)
	if _, ok := comp.(parser.PlainText); ok && maxChars > 0 {
		longest = min(longest, 2*maxChars)
	}
	return longest
}

// cellPrefixAllowance covers the heading number or the indented list marker
// that the renderer writes in front of the text. Without it, a text just
// under Excel's cell limit would be truncated without notice.
const cellPrefixAllowance = 100

// wrapAroundValues returns the component unchanged unless it is a paragraph
// that holds secret values, or literal reference notation, and is longer
// than a row. Such a paragraph is returned as one component per row, wrapped
// so that each value stays in one cell: the renderer's own wrapping could
// divide a value between two rows, and reverse conversion would then leave
// it in the Markdown. Literal notation is kept whole for the same round trip.
// A value that only a link target holds is not written to a row and does not
// count. tooLong names the values that cannot stay whole in a row.
func wrapAroundValues(comp parser.Component, names []string, value func(string) string, maxChars int) (rows []parser.Component, tooLong []string) {
	p, ok := comp.(parser.PlainText)
	if !ok || maxChars <= 0 {
		return []parser.Component{comp}, nil
	}
	var text strings.Builder
	for _, seg := range p.RichText {
		text.WriteString(seg.Text)
	}
	if utf8.RuneCountInString(text.String()) <= maxChars {
		return []parser.Component{comp}, nil
	}
	literals := secrets.Literals(text.String())
	var inRows, values []string // names and values that the rows hold
	for _, name := range names {
		v := value(name)
		if !strings.Contains(text.String(), v) {
			continue
		}
		inRows = append(inRows, name)
		values = append(values, v)
		if utf8.RuneCountInString(v) > maxChars && !slices.Contains(tooLong, name) {
			tooLong = append(tooLong, name)
		}
	}
	if len(tooLong) > 0 {
		return []parser.Component{comp}, tooLong
	}
	if len(values)+len(literals) == 0 {
		return []parser.Component{comp}, nil
	}
	wrapped, ok := secrets.WrapParagraph(p, append(literals, values...), maxChars)
	if !ok {
		// Literal notation that does not fit may be divided; values may not.
		if len(values) == 0 {
			return []parser.Component{comp}, nil
		}
		wrapped, ok = secrets.WrapParagraph(p, values, maxChars)
	}
	if !ok {
		// Overlapping occurrences of values are together longer than a row.
		return []parser.Component{comp}, slices.Compact(slices.Sorted(slices.Values(inRows)))
	}
	for _, row := range wrapped {
		rows = append(rows, row)
	}
	return rows, nil
}

func lineOf(comp parser.Component) int {
	switch c := comp.(type) {
	case parser.H1:
		return c.Line
	case parser.H2:
		return c.Line
	case parser.H3:
		return c.Line
	case parser.H4:
		return c.Line
	case parser.H5:
		return c.Line
	case parser.H6:
		return c.Line
	case parser.PlainText:
		return c.Line
	case *parser.Table:
		return c.Line
	case *parser.Code:
		return c.Line
	case parser.List:
		return c.Line
	case parser.Blockquote:
		return c.Line
	}
	return 0
}

func worksheetName(source string, used []string) string {
	file := filepath.Base(source)
	base := strings.Map(func(r rune) rune {
		if r < 32 || r == 0xfffe || r == 0xffff || strings.ContainsRune(`:\/?*[]`, r) {
			return '_'
		}
		return r
	}, strings.TrimSuffix(file, filepath.Ext(file)))
	if strings.TrimSpace(base) == "" {
		base = "Sheet"
	}
	if strings.EqualFold(base, "History") {
		base += "_"
	}
	for n := 1; ; n++ {
		suffix := ""
		if n > 1 {
			suffix = fmt.Sprintf(" (%d)", n)
		}
		// Excel measures sheet names in UTF-16 code units.
		prefix := base
		remaining := excelize.MaxSheetNameLength - len(suffix)
		for i, r := range base {
			remaining -= utf16.RuneLen(r)
			if remaining < 0 {
				prefix = base[:i]
				break
			}
		}
		name := prefix + suffix
		if strings.HasPrefix(name, "'") {
			name = "_" + name[1:]
		}
		if strings.HasSuffix(name, "'") {
			name = name[:len(name)-1] + "_"
		}
		if !slices.ContainsFunc(used, func(s string) bool { return strings.EqualFold(s, name) }) {
			return name
		}
	}
}

// A trailing separator also identifies a directory that Render will create.
func excelOutputPath(src, dst string) (string, error) {
	info, err := os.Stat(dst)
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("check output path %q: %w", dst, err)
	}
	if (info != nil && info.IsDir()) || (len(dst) > 0 && os.IsPathSeparator(dst[len(dst)-1])) {
		name := filepath.Base(src)
		return filepath.Join(dst, strings.TrimSuffix(name, filepath.Ext(name))+".xlsx"), nil
	}
	return dst, nil
}

func runReverse(args []string) error {
	fs := flag.NewFlagSet("reverse", flag.ExitOnError)

	var (
		cfgPath              string
		src                  string
		dst                  string
		noStripHeadingNumber bool
		imageDir             string
		sheetName            string
		allSheets            bool
		splitSheets          bool
		secretsPath          string
	)

	fs.StringVar(&cfgPath, "config", ".m2x.yml", "path to configuration file")
	fs.StringVar(&cfgPath, "c", ".m2x.yml", "path to configuration file (shorthand)")
	fs.StringVar(&src, "src", "", "input Excel file (overrides config)")
	fs.StringVar(&src, "s", "", "input Excel file (shorthand)")
	fs.StringVar(&dst, "dst", "", "output Markdown file or directory with --split-sheets (overrides config)")
	fs.StringVar(&dst, "d", "", "output Markdown file or directory (shorthand)")
	fs.BoolVar(&noStripHeadingNumber, "no-strip-heading-number", false, "do not strip heading numbers (1., 1.1., etc.)")
	fs.StringVar(&imageDir, "image-dir", "", "directory to save extracted images")
	fs.BoolVar(&splitSheets, "split-sheets", false, "write one Markdown file per selected sheet; -d specifies the directory")
	fs.BoolVar(&allSheets, "all-sheets", false, "convert all worksheets in workbook order")
	fs.StringVar(&sheetName, "sheet", "", "sheet name to convert")
	fs.StringVar(&secretsPath, "secrets", "", "YAML file whose values are written back as {{secret:NAME}} (overrides config)")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q: quote paths containing spaces", fs.Arg(0))
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// Determine src: CLI flag > config reverse.src > config dst
	if src != "" {
		cfg.Reverse.Src = src
	} else if cfg.Reverse.Src == "" {
		cfg.Reverse.Src = cfg.Dst
	}

	fs.Visit(func(f *flag.Flag) {
		if f.Name == "split-sheets" {
			cfg.Reverse.SplitSheets = splitSheets
		}
	})

	if dst != "" {
		cfg.Reverse.Dst = dst
	}
	if cfg.Reverse.Dst == "" {
		cfg.Reverse.Dst = strings.TrimSuffix(cfg.Reverse.Src, filepath.Ext(cfg.Reverse.Src))
		if !cfg.Reverse.SplitSheets {
			cfg.Reverse.Dst += ".md"
		}
	}
	outputDir := filepath.Dir(cfg.Reverse.Dst)
	if cfg.Reverse.SplitSheets {
		outputDir = cfg.Reverse.Dst
	}

	// Determine imageDir: CLI flag > config reverse.image_dir > "./images"
	if imageDir != "" {
		cfg.Reverse.ImageDir = imageDir
	}
	// Default is already set by config.DefaultConfig()

	// Determine stripHeadingNumber: if --no-strip-heading-number flag set, false; else config value
	if noStripHeadingNumber {
		cfg.Reverse.StripHeadingNumber = false
	}

	// Determine sheetName: CLI flag > config sheet_name
	if allSheets && sheetName != "" {
		return fmt.Errorf("--all-sheets and --sheet cannot be combined")
	}
	if allSheets {
		cfg.SheetName = ""
	} else if sheetName != "" {
		cfg.SheetName = sheetName
	} else if cfg.SheetName == config.DefaultConfig().SheetName {
		cfg.SheetName = ""
	}

	if secretsPath != "" {
		cfg.Secrets = secretsPath
	}
	var reverser *secrets.Reverser
	// Reports the values that stay in the written Markdown.
	reportLeft := func(path, markdown string) {}
	// Finds the values in the text of an error.
	inError := func(text string) []secrets.Match { return nil }
	if cfg.Secrets != "" {
		store, err := secrets.Load(cfg.Secrets)
		if err != nil {
			return err
		}
		left, _ := store.Reverser()
		addMarkdownForms(left)
		// An error quotes a sheet name with %q, which rewrites characters
		// such as ".
		quoted, _ := store.Reverser()
		quoted.AddForm(func(value string) string {
			q := strconv.Quote(value)
			return q[1 : len(q)-1]
		})
		inError = quoted.Find
		reportLeft = func(path, markdown string) {
			for _, m := range left.Find(store.MaskReferences(markdown)) {
				fmt.Fprintf(os.Stderr, "warning: %s:%d: the value of secret %q is still in the Markdown\n", path, 1+strings.Count(markdown[:m.Start], "\n"), m.Name)
			}
		}
		var warnings []string
		reverser, warnings = store.Reverser()
		for _, w := range warnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", w)
		}
		// A value may be quoted without the line feed that ends a YAML block
		// scalar. Text in shapes becomes Mermaid labels, which escape
		// characters such as &.
		reverser.AddForm(secrets.WithoutFinalLineFeeds)
		reverser.AddForm(reader.EscapeMermaidLabel)
	}

	r := reader.New(cfg, outputDir)
	sheets, err := r.ReadSheets(cfg.Reverse.Src)
	if err != nil {
		// The error can name a sheet, and a sheet name can hold a value.
		if found := inError(err.Error()); len(found) > 0 {
			return fmt.Errorf("read Excel file %q: the error is not shown because it contains the value of secret %q", cfg.Reverse.Src, found[0].Name)
		}
		return fmt.Errorf("read Excel file %q: %w", cfg.Reverse.Src, err)
	}
	valueInName := map[int]bool{} // by sheet number
	for _, sheet := range sheets {
		if reverser == nil {
			secrets.MarkLiterals(sheet.Components)
			continue
		}
		reverser.ReplaceComponents(sheet.Components)
		// Sheet names are not rewritten, and the file names of split sheets
		// hold them. A name written as a heading is reported with the Markdown.
		var inName []string
		if cfg.Reverse.SplitSheets {
			for _, m := range reverser.Find(sheet.Name) {
				if !slices.Contains(inName, m.Name) {
					inName = append(inName, m.Name)
				}
			}
		}
		sort.Strings(inName)
		valueInName[sheet.Number] = len(inName) > 0
		for _, name := range inName {
			fmt.Fprintf(os.Stderr, "warning: the name of sheet %d contains the value of secret %q, and so does the name of its file; sheet names are not rewritten\n", sheet.Number, name)
		}
		for _, w := range svgSecretWarnings(reverser, sheet.Components, outputDir) {
			fmt.Fprintf(os.Stderr, "warning: %s\n", w)
		}
	}

	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return fmt.Errorf("create output directory %q: %w", outputDir, err)
	}

	w := writer.New(cfg)
	if cfg.Reverse.SplitSheets {
		for _, sheet := range sheets {
			name := strings.Map(func(ch rune) rune {
				if ch < 32 || strings.ContainsRune(`<>:"/\|?*`, ch) {
					return '_'
				}
				return ch
			}, sheet.Name)
			path := filepath.Join(outputDir, fmt.Sprintf("%03d_%s.md", sheet.Number, name))
			markdown := secrets.EscapeLiterals(w.Write(sheet.Components))
			err := writeMarkdown(path, markdown)
			if valueInName[sheet.Number] {
				// The path holds the value, so messages give the number only.
				path = filepath.Join(outputDir, fmt.Sprintf("%03d_*.md", sheet.Number))
				if err != nil {
					err = fmt.Errorf("write Markdown file %q failed", path)
				}
			}
			if err != nil {
				return err
			}
			reportLeft(path, markdown)
		}
	} else {
		var blocks []parser.Component
		for _, sheet := range sheets {
			if reader.SheetNameHeadings(cfg, len(sheets)) {
				blocks = append(blocks, parser.H1{Text: sheet.Name})
			}
			blocks = append(blocks, sheet.Components...)
		}
		markdown := secrets.EscapeLiterals(w.Write(blocks))
		if err := writeMarkdown(cfg.Reverse.Dst, markdown); err != nil {
			return err
		}
		reportLeft(cfg.Reverse.Dst, markdown)
	}
	if reverser != nil {
		counts := reverser.Counts()
		names := make([]string, 0, len(counts))
		for name := range counts {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(os.Stderr, "secret %q: replaced %d time(s)\n", name, counts[name])
		}
		if len(names) == 0 {
			fmt.Fprintln(os.Stderr, "secrets: no value was found in the workbook")
		}
		for _, name := range reverser.AfterBackslash() {
			fmt.Fprintf(os.Stderr, "warning: secret %q follows a backslash in the workbook; the backslash makes the reference literal when the Markdown is converted to Excel again\n", name)
		}
	}
	fmt.Printf("Successfully converted %s → %s\n", cfg.Reverse.Src, cfg.Reverse.Dst)
	return nil
}

// svgSecretWarnings names the extracted SVG files that contain secret values.
// SVG text is not rewritten, so the values stay in those files.
func svgSecretWarnings(reverser *secrets.Reverser, components []parser.Component, outputDir string) []string {
	var warnings []string
	for _, comp := range components {
		img, ok := comp.(parser.Image)
		if !ok || !strings.EqualFold(filepath.Ext(img.Path), ".svg") {
			continue
		}
		path := filepath.Join(outputDir, filepath.FromSlash(img.Path))
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// SVG stores text with XML escapes such as &amp;.
		var names []string
		for _, text := range []string{string(data), html.UnescapeString(string(data))} {
			for _, m := range reverser.Find(text) {
				if !slices.Contains(names, m.Name) {
					names = append(names, m.Name)
				}
			}
		}
		sort.Strings(names)
		for _, name := range names {
			warnings = append(warnings, fmt.Sprintf("%s contains the value of secret %q; SVG files are not rewritten", path, name))
		}
	}
	return warnings
}

// addMarkdownForms makes the reverser find the values as Markdown holds them.
func addMarkdownForms(reverser *secrets.Reverser) {
	// A value may be quoted without the line feed that ends a YAML block scalar.
	reverser.AddForm(secrets.WithoutFinalLineFeeds)
	// "md2xls reverse" escapes characters such as | in table cells, writes a
	// line break in a table cell's inline code as &#10;, escapes characters
	// such as & in the Mermaid labels made from shapes, starts every line of a
	// blockquote with "> ", and removes the heading number or the list marker
	// that the start of a value can read like.
	reverser.AddForm(writer.EscapeTableCell)
	reverser.AddForm(func(value string) string {
		return strings.ReplaceAll(writer.EscapeTableCell(value), "<br>", "&#10;")
	})
	// In a table cell typed by hand, | is the one character that needs an escape.
	reverser.AddForm(func(value string) string { return strings.ReplaceAll(value, "|", `\|`) })
	reverser.AddForm(reader.EscapeMermaidLabel)
	reverser.AddForm(func(value string) string { return strings.ReplaceAll(value, "\n", "\n> ") })
	reverser.AddForm(reader.WithoutHeadingNumber)
	reverser.AddForm(reader.WithoutListPrefix)
}

// runSecrets handles "md2xls secrets check", which a pre-commit hook calls to
// keep secret values out of committed Markdown.
func runSecrets(args []string) error {
	const usage = "usage: md2xls secrets check [-c CONFIG] [--secrets FILE] FILE.md ..."
	if len(args) == 0 || args[0] != "check" {
		return fmt.Errorf("%s", usage)
	}
	fs := flag.NewFlagSet("secrets check", flag.ExitOnError)
	var cfgPath, secretsPath string
	fs.StringVar(&cfgPath, "config", ".m2x.yml", "path to configuration file")
	fs.StringVar(&cfgPath, "c", ".m2x.yml", "path to configuration file (shorthand)")
	fs.StringVar(&secretsPath, "secrets", "", "YAML file with the secret values (overrides config)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("%s", usage)
	}
	// The flag package stops reading options at the first file name, so an
	// option written after it would be taken for a file. After "--", a name
	// that starts with "-" is a file.
	read := len(args) - fs.NArg()
	if args[read-1] != "--" && slices.ContainsFunc(fs.Args(), func(arg string) bool { return strings.HasPrefix(arg, "-") }) {
		return fmt.Errorf("write the options before the files\n%s", usage)
	}
	if secretsPath == "" {
		cfg, err := config.Load(cfgPath)
		if err != nil {
			return fmt.Errorf("load config: %w", err)
		}
		secretsPath = cfg.Secrets
	}
	if secretsPath == "" {
		return fmt.Errorf("no secrets file is given: use --secrets FILE, or secrets in the configuration file")
	}
	store, err := secrets.Load(secretsPath)
	if err != nil {
		return err
	}
	reverser, _ := store.Reverser()
	if reverser.Len() == 0 {
		fmt.Fprintf(os.Stderr, "warning: secrets file %q has no value of %d or more characters, so nothing is checked\n", secretsPath, secrets.MinReverseLength)
	}
	addMarkdownForms(reverser)

	found := 0
	for _, file := range fs.Args() {
		data, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("read %q: %w", file, err)
		}
		// A multi-line value holds line feeds only. The line numbers stay the same.
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		for _, m := range reverser.Find(store.MaskReferences(text)) {
			found++
			fmt.Printf("%s:%d: %s\n", file, 1+strings.Count(text[:m.Start], "\n"), m.Name)
		}
	}
	if found > 0 {
		return fmt.Errorf("found %d secret value(s) in the checked files", found)
	}
	return nil
}

func writeMarkdown(path, md string) error {
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		return fmt.Errorf("write Markdown file %q: %w", path, err)
	}
	return nil
}

const defaultConfigFile = ".m2x.yml"

func runInit() error {
	if _, err := os.Stat(defaultConfigFile); err == nil {
		fmt.Fprintf(os.Stderr, "%s already exists\n", defaultConfigFile)
		return nil
	}

	const content = `# md2xls configuration file
# See https://github.com/HituziANDO/md2xls for full documentation.

# Input Markdown path or ordered list, e.g. src: [cover.md, design.md]
src: README.md

# Output Excel file path
dst: README.xlsx

# Font settings for body text, headings, tables, and list items
text:
  font:
    family: Meiryo UI
    size: 11

# Font settings for code blocks and inline code
code:
  font:
    family: Arial
    size: 10.5

# Maximum characters per line before wrapping into multiple rows
max_num_of_characters_per_line: 120

# Enable heading auto-numbering for H1-H4 (e.g. 1., 1.1., 1.1.1., 1.1.1.1.)
# H5 and H6 are always rendered without numbering.
# Can also be disabled with the --no-heading-number CLI flag.
heading_number: true

# Sheet name for single-file export. Multiple inputs use their filenames.
sheet_name: Sheet1

# Byte threshold for merging table columns (columns exceeding this are merged across two Excel columns)
table_merge_threshold: 80

# Optional YAML file with the values for {{secret:NAME}} references.
# Markdown holds only the names; the values are filled in when Excel is written
# and turned back into names by "md2xls reverse". Nested keys are joined with
# "." (password under smtp is smtp.password). Keep this file out of git.
# Can also be set with the --secrets CLI flag.
# secrets: secrets.yml

# Heading font sizes (pt) for each level
heading_font_size:
  h1: 24
  h2: 20
  h3: 16
  h4: 14
  h5: 12
  h6: 11

# Optional image policy. Defaults allow HTTP(S) and warn if an image fails.
# images:
#   local_only: false
#   missing: warn
#   svg_zoom: 1  # pixels per display pixel for SVG images; the display size stays the same
#   original_size: false  # true keeps images taller than 736 pixels at their own size

# Optional individual column width overrides (Excel character units).
# column_widths:
#   A: 14
#   B: 34

# Optional print settings. Unset keys keep the default Excel layout.
# print:
#   paper: A4
#   orientation: landscape
#   fit_to_width: 1
#   fit_to_height: 0  # 0 means no page limit on this axis
#   area: A1:C40

# Reverse conversion settings (Excel → Markdown)
reverse:
  # split_sheets: false
  # image_dir: ./images
  # strip_heading_number: true
  # code_blocks:
  #   line_patterns: ['^mytool(\s|$)']  # Additional Go regexes for lines in a shaded region.
  #   fill_colors: ['#E2F0D9']         # Include regions of these colors regardless of text.
`

	if err := os.WriteFile(defaultConfigFile, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", defaultConfigFile, err)
	}

	return nil
}
