package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if !slices.Equal(cfg.Sources, []string{"README.md"}) {
		t.Errorf("Src: got %q, want %q", cfg.Sources, "README.md")
	}
	if cfg.Dst != "README.xlsx" {
		t.Errorf("Dst: got %q, want %q", cfg.Dst, "README.xlsx")
	}
	if cfg.Text.Family != "Meiryo UI" {
		t.Errorf("Text.Family: got %q, want %q", cfg.Text.Family, "Meiryo UI")
	}
	if cfg.Text.Size != 11.0 {
		t.Errorf("Text.Size: got %f, want %f", cfg.Text.Size, 11.0)
	}
	if cfg.Code.Family != "Arial" {
		t.Errorf("Code.Family: got %q, want %q", cfg.Code.Family, "Arial")
	}
	if cfg.Code.Size != 10.5 {
		t.Errorf("Code.Size: got %f, want %f", cfg.Code.Size, 10.5)
	}
	if cfg.MaxNumOfCharactersPerLine != 120 {
		t.Errorf("MaxNumOfCharactersPerLine: got %d, want %d", cfg.MaxNumOfCharactersPerLine, 120)
	}
	if cfg.HeadingNumber != true {
		t.Errorf("HeadingNumber: got %v, want true", cfg.HeadingNumber)
	}
}

func TestDefaultConfig_HeadingFontSize(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.HeadingFontSize.H1 != 24 {
		t.Errorf("H1: got %v, want 24", cfg.HeadingFontSize.H1)
	}
	if cfg.HeadingFontSize.H2 != 20 {
		t.Errorf("H2: got %v, want 20", cfg.HeadingFontSize.H2)
	}
	if cfg.HeadingFontSize.H3 != 16 {
		t.Errorf("H3: got %v, want 16", cfg.HeadingFontSize.H3)
	}
	if cfg.HeadingFontSize.H4 != 14 {
		t.Errorf("H4: got %v, want 14", cfg.HeadingFontSize.H4)
	}
	if cfg.HeadingFontSize.H5 != 12 {
		t.Errorf("H5: got %v, want 12", cfg.HeadingFontSize.H5)
	}
	if cfg.HeadingFontSize.H6 != 11 {
		t.Errorf("H6: got %v, want 11", cfg.HeadingFontSize.H6)
	}
}

func TestLoad_MissingFile(t *testing.T) {
	cfg, err := Load("/nonexistent/path/config.yml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	def := DefaultConfig()
	if !slices.Equal(cfg.Sources, def.Sources) {
		t.Errorf("Src: got %q, want %q", cfg.Sources, def.Sources)
	}
	if cfg.Dst != def.Dst {
		t.Errorf("Dst: got %q, want %q", cfg.Dst, def.Dst)
	}
	if cfg.Text.Family != def.Text.Family {
		t.Errorf("Text.Family: got %q, want %q", cfg.Text.Family, def.Text.Family)
	}
	if cfg.Text.Size != def.Text.Size {
		t.Errorf("Text.Size: got %f, want %f", cfg.Text.Size, def.Text.Size)
	}
	if cfg.Code.Family != def.Code.Family {
		t.Errorf("Code.Family: got %q, want %q", cfg.Code.Family, def.Code.Family)
	}
	if cfg.Code.Size != def.Code.Size {
		t.Errorf("Code.Size: got %f, want %f", cfg.Code.Size, def.Code.Size)
	}
	if cfg.MaxNumOfCharactersPerLine != def.MaxNumOfCharactersPerLine {
		t.Errorf("MaxNumOfCharactersPerLine: got %d, want %d", cfg.MaxNumOfCharactersPerLine, def.MaxNumOfCharactersPerLine)
	}
}

func TestLoad_ValidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")

	yaml := `src: "input.md"
dst: "output.xlsx"
text:
  font:
    family: "Helvetica"
    size: 14.0
code:
  font:
    family: "Courier"
    size: 12.0
max_num_of_characters_per_line: 80
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !slices.Equal(cfg.Sources, []string{"input.md"}) {
		t.Errorf("Src: got %q, want %q", cfg.Sources, "input.md")
	}
	if cfg.Dst != "output.xlsx" {
		t.Errorf("Dst: got %q, want %q", cfg.Dst, "output.xlsx")
	}
	if cfg.Text.Family != "Helvetica" {
		t.Errorf("Text.Family: got %q, want %q", cfg.Text.Family, "Helvetica")
	}
	if cfg.Text.Size != 14.0 {
		t.Errorf("Text.Size: got %f, want %f", cfg.Text.Size, 14.0)
	}
	if cfg.Code.Family != "Courier" {
		t.Errorf("Code.Family: got %q, want %q", cfg.Code.Family, "Courier")
	}
	if cfg.Code.Size != 12.0 {
		t.Errorf("Code.Size: got %f, want %f", cfg.Code.Size, 12.0)
	}
	if cfg.MaxNumOfCharactersPerLine != 80 {
		t.Errorf("MaxNumOfCharactersPerLine: got %d, want %d", cfg.MaxNumOfCharactersPerLine, 80)
	}
}

func TestLoad_PartialYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")

	yaml := `src: "custom.md"
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	def := DefaultConfig()
	if !slices.Equal(cfg.Sources, []string{"custom.md"}) {
		t.Errorf("Src: got %q, want %q", cfg.Sources, "custom.md")
	}
	// All other fields should be defaults
	if cfg.Dst != def.Dst {
		t.Errorf("Dst: got %q, want %q", cfg.Dst, def.Dst)
	}
	if cfg.Text.Family != def.Text.Family {
		t.Errorf("Text.Family: got %q, want %q", cfg.Text.Family, def.Text.Family)
	}
	if cfg.Text.Size != def.Text.Size {
		t.Errorf("Text.Size: got %f, want %f", cfg.Text.Size, def.Text.Size)
	}
	if cfg.Code.Family != def.Code.Family {
		t.Errorf("Code.Family: got %q, want %q", cfg.Code.Family, def.Code.Family)
	}
	if cfg.Code.Size != def.Code.Size {
		t.Errorf("Code.Size: got %f, want %f", cfg.Code.Size, def.Code.Size)
	}
	if cfg.MaxNumOfCharactersPerLine != def.MaxNumOfCharactersPerLine {
		t.Errorf("MaxNumOfCharactersPerLine: got %d, want %d", cfg.MaxNumOfCharactersPerLine, def.MaxNumOfCharactersPerLine)
	}
}

func TestLoad_InvalidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")

	invalidYAML := `src: [invalid
  yaml: {{broken
`
	if err := os.WriteFile(path, []byte(invalidYAML), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid YAML, got nil")
	}
}

func TestLoadInvalidCodeBlockRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	for _, tc := range []struct{ key, value string }{
		{"line_patterns", "'['"},
		{"line_patterns", "''"},
		{"fill_colors", "'#XX1234'"},
		{"fill_colors", "'#FFFFFF'"},
	} {
		cfg := "reverse:\n  code_blocks:\n    " + tc.key + ": [" + tc.value + "]\n"
		if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "reverse.code_blocks."+tc.key+"[0]") {
			t.Errorf("%s: got %v, want error identifying invalid rule", cfg, err)
		}
	}
}

func TestLoad_PartialFontOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")

	// Only override text font family, not size
	yaml := `text:
  font:
    family: "Comic Sans"
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Text.Family != "Comic Sans" {
		t.Errorf("Text.Family: got %q, want %q", cfg.Text.Family, "Comic Sans")
	}
	// Size should remain default
	if cfg.Text.Size != 11.0 {
		t.Errorf("Text.Size: got %f, want %f (default)", cfg.Text.Size, 11.0)
	}
}

func TestLoad_HeadingNumberFalse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")

	yaml := `heading_number: false
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.HeadingNumber != false {
		t.Errorf("HeadingNumber: got %v, want false", cfg.HeadingNumber)
	}
}

func TestLoad_HeadingFontSizePartial(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	yaml := "heading_font_size:\n  h1: 30\n  h3: 18\n"
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HeadingFontSize.H1 != 30 {
		t.Errorf("H1: got %v, want 30", cfg.HeadingFontSize.H1)
	}
	if cfg.HeadingFontSize.H2 != 20 {
		t.Errorf("H2: got %v, want 20 (default)", cfg.HeadingFontSize.H2)
	}
	if cfg.HeadingFontSize.H3 != 18 {
		t.Errorf("H3: got %v, want 18", cfg.HeadingFontSize.H3)
	}
	if cfg.HeadingFontSize.H4 != 14 {
		t.Errorf("H4: got %v, want 14 (default)", cfg.HeadingFontSize.H4)
	}
	if cfg.HeadingFontSize.H5 != 12 {
		t.Errorf("H5: got %v, want 12 (default)", cfg.HeadingFontSize.H5)
	}
	if cfg.HeadingFontSize.H6 != 11 {
		t.Errorf("H6: got %v, want 11 (default)", cfg.HeadingFontSize.H6)
	}
}

func TestLoad_HeadingNumberDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")

	yaml := `src: "input.md"
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.HeadingNumber != true {
		t.Errorf("HeadingNumber: got %v, want true (default)", cfg.HeadingNumber)
	}
}

func TestDefaultConfig_SheetName(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.SheetName != "Sheet1" {
		t.Errorf("SheetName: got %q, want %q", cfg.SheetName, "Sheet1")
	}
}

func TestLoad_SheetName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	yaml := "sheet_name: mysheet\n"
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.SheetName != "mysheet" {
		t.Errorf("SheetName: got %q, want %q", cfg.SheetName, "mysheet")
	}
}

func TestLoad_SheetNameDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	yaml := "src: input.md\n"
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.SheetName != "Sheet1" {
		t.Errorf("SheetName: got %q, want %q (default)", cfg.SheetName, "Sheet1")
	}
}

func TestLoadExportOptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.yml")
	success := `images:
  local_only: true
  missing: error
  svg_zoom: 2.5
  original_size: true
column_widths:
  A: 15.5
print:
  paper: A4
  orientation: landscape
  fit_to_width: 1
  fit_to_height: 0
  area: A1:F40
`
	for _, tc := range []struct {
		name, yaml string
		wantError  bool
	}{
		{"valid options", success, false},
		{"invalid image mode", "images: {missing: ignore}", true},
		{"local policy cannot skip", "images: {local_only: true, missing: warn}", true},
		{"SVG zoom below 1", "images: {svg_zoom: 0.5}", true},
		{"negative SVG zoom", "images: {svg_zoom: -2}", true},
		{"SVG zoom not a number", "images: {svg_zoom: .nan}", true},
		{"infinite SVG zoom", "images: {svg_zoom: .inf}", true},
		{"invalid orientation", "print: {orientation: square}", true},
		{"invalid paper", "print: {paper: Unknown}", true},
		{"invalid fit", "print: {fit_to_width: -1}", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(path)
			if tc.wantError {
				if err == nil {
					t.Fatal("expected invalid config error")
				}
				return
			}
			if err != nil || !cfg.Images.LocalOnly || cfg.Images.Missing != "error" || cfg.Images.SVGZoom != 2.5 || !cfg.Images.OriginalSize || cfg.ColumnWidths["A"] != 15.5 ||
				cfg.Print.Orientation != "landscape" || cfg.Print.Paper != "A4" || cfg.Print.Area != "A1:F40" ||
				cfg.Print.FitToWidth == nil || *cfg.Print.FitToWidth != 1 || cfg.Print.FitToHeight == nil || *cfg.Print.FitToHeight != 0 {
				t.Fatalf("did not parse export settings: %+v, %v", cfg, err)
			}
		})
	}
}

func TestLoadSecretsPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("secrets: private/values.yml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Secrets != "private/values.yml" {
		t.Errorf("Secrets: got %q, want %q", cfg.Secrets, "private/values.yml")
	}
	if DefaultConfig().Secrets != "" {
		t.Error("Secrets must be unset by default")
	}
}
