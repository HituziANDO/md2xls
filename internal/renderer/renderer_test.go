package renderer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HituziANDO/md2xls/internal/config"
	"github.com/HituziANDO/md2xls/internal/parser"
	"github.com/xuri/excelize/v2"
)

func TestRender_SimpleDocument(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "output.xlsx")

	cfg := config.DefaultConfig()
	cfg.Dst = dst
	cfg.Sources[0] = "test.md"

	components := []parser.Component{
		parser.H1{Text: "Title", Chapter: 1, Line: 1},
		parser.PlainText{Text: "Hello world", Chapter: 1, Section: 0, Term: 0, Line: 2},
	}

	r := New(cfg)
	err := r.Render(components)
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	// Verify file was created
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("output file not found: %v", err)
	}
	if info.Size() == 0 {
		t.Error("output file is empty")
	}
}

func TestRender_AllComponentTypes(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "all_types.xlsx")

	cfg := config.DefaultConfig()
	cfg.Dst = dst
	cfg.Sources[0] = "test.md"

	table := &parser.Table{
		Header:  []string{"Col1", "Col2"},
		Data:    [][]string{{"A", "B"}, {"C", "D"}},
		Chapter: 1, Section: 1, Term: 0, Line: 5,
	}

	code := &parser.Code{
		Codes:   []string{"line1", "line2"},
		Lang:    "go",
		Chapter: 1, Section: 1, Term: 0, Line: 10,
	}

	components := []parser.Component{
		parser.H1{Text: "Chapter", Chapter: 1, Line: 1},
		parser.H2{Text: "Section", Chapter: 1, Section: 1, Line: 2},
		parser.H3{Text: "Term", Chapter: 1, Section: 1, Term: 1, Line: 3},
		parser.PlainText{Text: "Some text", Chapter: 1, Section: 1, Term: 1, Line: 4},
		table,
		code,
		parser.List{
			Items: []parser.ListItem{
				{Text: "item1", Ordered: false, Indent: 0},
				{Text: "item2", Ordered: true, Number: 1, Indent: 0},
			},
			Chapter: 1, Section: 1, Term: 1, Line: 15,
		},
		parser.HorizontalRule{Chapter: 1, Section: 1, Term: 1, Line: 20},
		parser.PlainText{Text: "", Chapter: 1, Section: 1, Term: 1, Line: 21},
	}

	r := New(cfg)
	err := r.Render(components)
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("output file not found: %v", err)
	}
	if info.Size() == 0 {
		t.Error("output file is empty")
	}
}

func TestRender_OutputDirectoryAutoCreated(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "sub", "dir", "output.xlsx")

	cfg := config.DefaultConfig()
	cfg.Dst = dst
	cfg.Sources[0] = "test.md"

	components := []parser.Component{
		parser.PlainText{Text: "text", Chapter: 0, Section: 0, Term: 0, Line: 1},
	}

	r := New(cfg)
	err := r.Render(components)
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("output file not found in auto-created directory: %v", err)
	}
}

func TestRender_EmptyComponents(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "empty.xlsx")

	cfg := config.DefaultConfig()
	cfg.Dst = dst
	cfg.Sources[0] = "test.md"

	r := New(cfg)
	err := r.Render([]parser.Component{})
	if err != nil {
		t.Fatalf("Render failed with empty components: %v", err)
	}

	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("output file not found: %v", err)
	}
}

func TestRender_PlainTextSplitByMaxChars(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "split.xlsx")

	cfg := config.DefaultConfig()
	cfg.Dst = dst
	cfg.Sources[0] = "test.md"
	cfg.MaxNumOfCharactersPerLine = 5

	components := []parser.Component{
		parser.PlainText{Text: "abcdefghij", Chapter: 0, Section: 0, Term: 0, Line: 1},
	}

	r := New(cfg)
	err := r.Render(components)
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("output file not found: %v", err)
	}
}

func TestRender_CustomSheetName(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "sheet.xlsx")

	cfg := config.DefaultConfig()
	cfg.Dst = dst
	cfg.Sources[0] = "test.md"
	cfg.SheetName = "CustomSheet"

	components := []parser.Component{
		parser.PlainText{Text: "test", Chapter: 0, Section: 0, Term: 0, Line: 1},
	}

	r := New(cfg)
	err := r.Render(components)
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	// Open and verify sheet name
	f, err := excelize.OpenFile(dst)
	if err != nil {
		t.Fatalf("open xlsx: %v", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	found := false
	for _, s := range sheets {
		if s == "CustomSheet" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected sheet 'CustomSheet', got sheets: %v", sheets)
	}
}

func TestRender_TableRowHeights(t *testing.T) {
	row := func(cells ...string) string { return "| " + strings.Join(cells, " | ") + " |\n" }
	oneColumn := func(cells ...string) string {
		md := row("H") + row("---")
		for _, cell := range cells {
			md += row(cell)
		}
		return md
	}
	a := func(n int) string { return strings.Repeat("a", n) }
	tests := []struct {
		name      string
		threshold int
		md        string
		want      []float64 // heights of the data rows, which start at row 2
	}{
		{"long row caps at 409 and short rows stay short", 0,
			oneColumn(a(600), "b", "b", "b", "b", "b", "b", "b", "b", "b"),
			[]float64{409, 15, 15, 15, 15, 15, 15, 15, 15, 15}},
		{"two merged columns do not multiply", 0, row("H1", "H2") + row("---", "---") + row(a(100), a(100)), []float64{75}},
		{"merged cell under 20 bytes keeps one line", 10, oneColumn(a(15)), []float64{15}},
		{"line breaks count as lines", 0, oneColumn(a(300), strings.Repeat("aaaaa<br>", 9)+"aaaaa"), []float64{225, 150}},
		{"cell that is not merged counts", 0, row("H1", "H2") + row("---", "---") + row(a(100), a(30)) + row("b", a(30)), []float64{75, 30}},
		{"559 bytes", 0, oneColumn(a(559)), []float64{405}},
		{"99 bytes", 0, oneColumn(a(99)), []float64{60}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.Sources[0], cfg.Dst = "test.md", filepath.Join(t.TempDir(), "output.xlsx")
			if tt.threshold > 0 {
				cfg.TableMergeThreshold = tt.threshold
			}
			if err := New(cfg).Render(parser.Parse(tt.md)); err != nil {
				t.Fatalf("Render failed: %v", err)
			}
			f, err := excelize.OpenFile(cfg.Dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			for i, want := range tt.want {
				got, err := f.GetRowHeight(cfg.SheetName, i+2)
				if err != nil || got != want {
					t.Errorf("row %d height = %v, want %v: %v", i+2, got, want, err)
				}
			}
		})
	}
}
