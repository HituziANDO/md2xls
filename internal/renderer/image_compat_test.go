package renderer

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HituziANDO/md2xls/internal/config"
	"github.com/HituziANDO/md2xls/internal/parser"
	"github.com/xuri/excelize/v2"
)

func TestRenderLiteralImageNamesAndDisplaySize(t *testing.T) {
	// 529 and 2532 scale to 409.00000000000006 points, just over Excel's row-height limit.
	for _, height := range []int{300, 529, 600, 920, 2532} {
		t.Run(fmt.Sprintf("%d pixels", height), func(t *testing.T) {
			img := image.NewRGBA(image.Rect(0, 0, 300, height))
			dir := t.TempDir()
			var pngBytes, jpgBytes bytes.Buffer
			if err := png.Encode(&pngBytes, img); err != nil {
				t.Fatal(err)
			}
			if err := jpeg.Encode(&jpgBytes, img, nil); err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string][]byte{
				"preview-100%.png": pngBytes.Bytes(), "my%20preview.png": pngBytes.Bytes(),
				"comparison.jpg": jpgBytes.Bytes(),
			} {
				if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			cfg := config.DefaultConfig()
			cfg.Sources[0], cfg.Dst = filepath.Join(dir, "test.md"), filepath.Join(dir, "test.xlsx")
			cfg.Images.LocalOnly = true
			components := parser.Parse("![First](preview-100%.png)\n\n![Second](my%20preview.png)\n\n![Third](comparison.jpg)\n")
			if err := New(cfg).Render(components); err != nil {
				t.Fatal(err)
			}
			z, err := zip.OpenReader(cfg.Dst)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			payload, err := fsRead(z, "xl/media/image1.png")
			if err != nil || !bytes.Equal(pngBytes.Bytes(), payload) {
				t.Fatal("first PNG is not preserved")
			}
			anchors := readAnchors(t, z)
			var sizes []anchorSize
			var anchorRows []int
			for _, anchor := range anchors {
				sizes = append(sizes, anchor.Size)
				anchorRows = append(anchorRows, anchor.Row)
			}
			if len(sizes) != 3 || sizes[0] != sizes[1] || sizes[0] != sizes[2] {
				t.Fatalf("PNG should use the same dimensions as JPEG: %v", sizes)
			}
			if height == 600 && sizes[0] != (anchorSize{300 * 9525, 600 * 9525}) {
				t.Fatalf("legacy display dimension changed: %v", sizes[0])
			}
			f, err := excelize.OpenFile(cfg.Dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			imageRow, err := f.GetRowHeight(cfg.SheetName, anchorRows[0]+1)
			if want := min(float64(height), excelize.MaxRowHeight); err != nil || math.Abs(imageRow-want) > 1e-9 {
				t.Fatalf("image row height = %v, want %v: %v", imageRow, want, err)
			}
			a, ae := f.GetRowHeight(cfg.SheetName, anchorRows[0]+2)
			b, be := f.GetRowHeight(cfg.SheetName, anchorRows[2]+2)
			if ae != nil || be != nil || a != b {
				t.Fatalf("padding rows differ: %.2f, %.2f, %v, %v", a, b, ae, be)
			}
		})
	}
}

// anchorSize is a picture size in EMU, 9525 per pixel.
type anchorSize struct {
	W int `xml:"cx,attr"`
	H int `xml:"cy,attr"`
}

type drawingAnchor struct {
	XMLName xml.Name
	Row     int        `xml:"from>row"`
	Size    anchorSize `xml:"ext"`
}

// readAnchors returns the picture anchors of the first drawing, each of
// which must place its picture by a start cell and a size.
func readAnchors(t *testing.T, z *zip.ReadCloser) []drawingAnchor {
	t.Helper()
	payload, err := fsRead(z, "xl/drawings/drawing1.xml")
	if err != nil {
		t.Fatal(err)
	}
	var drawing struct {
		Anchors []drawingAnchor `xml:",any"`
	}
	if err := xml.Unmarshal(payload, &drawing); err != nil {
		t.Fatal(err)
	}
	for _, anchor := range drawing.Anchors {
		if anchor.XMLName.Local != "oneCellAnchor" {
			t.Fatalf("picture anchored by %s, want oneCellAnchor", anchor.XMLName.Local)
		}
	}
	return drawing.Anchors
}

func TestRenderImageRowsHoldPicture(t *testing.T) {
	// Pictures up to 409 pixels tall fit their image row, and pictures over
	// 736 pixels are shrunk to 736; these keep their padding. Pictures in
	// between reach into the padding row, which grows to hold them.
	for _, tc := range []struct {
		height      int
		wantPadding float64 // 0: the padding grows
	}{
		{100, 100.0 / 6}, {300, 50}, {409, 409.0 / 6}, {550, 409.0 / 6},
		{600, 0}, {700, 0}, {736, 0},
		{737, 204.5}, {920, 204.5}, {2532, 204.5},
	} {
		t.Run(fmt.Sprintf("%d pixels", tc.height), func(t *testing.T) {
			dir := t.TempDir()
			var data bytes.Buffer
			if err := png.Encode(&data, image.NewGray(image.Rect(0, 0, 300, tc.height))); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "shot.png"), data.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			cfg := config.DefaultConfig()
			cfg.Sources[0], cfg.Dst = filepath.Join(dir, "doc.md"), filepath.Join(dir, "doc.xlsx")
			if err := New(cfg).Render(parser.Parse("![shot](shot.png)\n\nafter\n")); err != nil {
				t.Fatal(err)
			}
			z, err := zip.OpenReader(cfg.Dst)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			anchors := readAnchors(t, z)
			if len(anchors) != 1 {
				t.Fatalf("got %d pictures", len(anchors))
			}
			f, err := excelize.OpenFile(cfg.Dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			imageRow := anchors[0].Row + 1
			rowHeight, err := f.GetRowHeight(cfg.SheetName, imageRow)
			if err != nil {
				t.Fatal(err)
			}
			padding, err := f.GetRowHeight(cfg.SheetName, imageRow+1)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantPadding != 0 && math.Abs(padding-tc.wantPadding) > 1e-9 {
				t.Errorf("padding = %v, want %v", padding, tc.wantPadding)
			}
			if tc.wantPadding == 0 && padding <= 409.0/6 {
				t.Errorf("padding = %v, want more than %v", padding, 409.0/6)
			}
			// Row heights are points, 12700 EMU each.
			picture := float64(anchors[0].Size.H) / 12700
			if gap := rowHeight + padding - picture; gap < 0.15*rowHeight-1e-9 {
				t.Errorf("picture of %v points leaves %v points under it in rows of %v and %v", picture, gap, rowHeight, padding)
			}
			// The paragraph starts with a blank row right under the padding.
			if text, err := f.GetCellValue(cfg.SheetName, fmt.Sprintf("A%d", imageRow+3)); err != nil || text != "after" {
				t.Errorf("text after the picture = %q, %v", text, err)
			}
		})
	}
}

func TestRenderSVGWithEmbeddedScreenshot(t *testing.T) {
	if _, err := exec.LookPath("rsvg-convert"); err != nil {
		t.Skip("rsvg-convert is required for SVG input")
	}
	dir := t.TempDir()
	screenshot := image.NewRGBA(image.Rect(0, 0, 1, 1))
	screenshot.SetRGBA(0, 0, color.RGBA{G: 255, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, screenshot); err != nil {
		t.Fatal(err)
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="20" height="10"><image width="20" height="10" preserveAspectRatio="none" xlink:href="data:image/png;base64,` + base64.StdEncoding.EncodeToString(data.Bytes()) + `"/><rect width="10" height="10" fill="red"/></svg>`
	if err := os.WriteFile(filepath.Join(dir, "layout.svg"), []byte(svg), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Sources[0] = filepath.Join(dir, "layout.md")
	cfg.Dst = filepath.Join(dir, "layout.xlsx")
	cfg.Images.LocalOnly = true
	if err := New(cfg).Render(parser.Parse("![layout](layout.svg)")); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(cfg.Dst)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	media, err := fsRead(z, "xl/media/image1.png")
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(media))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		x    int
		want color.NRGBA
	}{
		{5, color.NRGBA{R: 255, A: 255}}, {15, color.NRGBA{G: 255, A: 255}},
	} {
		if got := color.NRGBAModel.Convert(img.At(tc.x, 5)); got != tc.want {
			t.Errorf("pixel %d: got %v, want %v", tc.x, got, tc.want)
		}
	}
}

func TestScaleToKeepsDisplaySize(t *testing.T) {
	for pixels := 1; pixels <= 1500; pixels++ {
		for display := 1; display <= 1500; display++ {
			if got := int(float64(pixels) * scaleTo(display, pixels)); got != display {
				t.Fatalf("%d pixels scaled to %d: got %d", pixels, display, got)
			}
		}
	}
}

func TestRenderSVGZoom(t *testing.T) {
	if _, err := exec.LookPath("rsvg-convert"); err != nil {
		t.Skip("rsvg-convert is required for SVG input")
	}
	dir := t.TempDir()
	// A width with a fraction checks that the display size matches the
	// unzoomed rendering, which rounds it up to 101 pixels.
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="100.2" height="50"><rect width="40" height="20" fill="blue"/></svg>`
	if err := os.WriteFile(filepath.Join(dir, "chart.svg"), []byte(svg), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		zoom               float64
		pixelW, pixelH     int
		displayW, displayH int
	}{
		{0, 101, 50, 101, 50},
		{3, 301, 150, 101, 50},
	} {
		t.Run(fmt.Sprintf("zoom %g", tc.zoom), func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.Sources[0], cfg.Dst = filepath.Join(dir, "chart.md"), filepath.Join(dir, fmt.Sprintf("chart-%g.xlsx", tc.zoom))
			cfg.Images.LocalOnly = true
			cfg.Images.SVGZoom = tc.zoom
			if err := New(cfg).Render(parser.Parse("![chart](chart.svg)")); err != nil {
				t.Fatal(err)
			}
			z, err := zip.OpenReader(cfg.Dst)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			media, err := fsRead(z, "xl/media/image1.png")
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(media))
			if err != nil {
				t.Fatal(err)
			}
			if size := img.Bounds().Size(); size.X != tc.pixelW || size.Y != tc.pixelH {
				t.Errorf("embedded PNG is %v, want %dx%d", size, tc.pixelW, tc.pixelH)
			}
			anchors := readAnchors(t, z)
			if want := (anchorSize{tc.displayW * 9525, tc.displayH * 9525}); len(anchors) != 1 || anchors[0].Size != want {
				t.Errorf("display size = %v, want %v", anchors, want)
			}
		})
	}
}

func TestRenderImageOriginalSize(t *testing.T) {
	const width, height = 300, 2532
	img := image.NewGray(image.Rect(0, 0, width, height))
	var pngBytes, jpgBytes bytes.Buffer
	if err := png.Encode(&pngBytes, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpgBytes, img, nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"tall.png": pngBytes.Bytes(), "tall.jpg": jpgBytes.Bytes()} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
			cfg := config.DefaultConfig()
			cfg.Sources[0], cfg.Dst = filepath.Join(dir, "doc.md"), filepath.Join(dir, "doc.xlsx")
			cfg.Images.OriginalSize = true
			if err := New(cfg).Render(parser.Parse("![tall](" + name + ")\n\nafter\n")); err != nil {
				t.Fatal(err)
			}
			z, err := zip.OpenReader(cfg.Dst)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			anchors := readAnchors(t, z)
			if want := (anchorSize{width * 9525, height * 9525}); len(anchors) != 1 || anchors[0].Size != want {
				t.Fatalf("display size = %v, want %v", anchors, want)
			}
			f, err := excelize.OpenFile(cfg.Dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			rows, err := f.GetRows(cfg.SheetName)
			if err != nil {
				t.Fatal(err)
			}
			imageRow := anchors[0].Row + 1
			// The paragraph starts with a blank row right under the padding.
			textRow := slices.IndexFunc(rows, func(row []string) bool { return len(row) > 0 && row[0] == "after" }) + 1
			if textRow <= imageRow+2 {
				t.Fatalf("text after the picture at row %d, image at row %d", textRow, imageRow)
			}
			rowHeight, err := f.GetRowHeight(cfg.SheetName, imageRow)
			if err != nil {
				t.Fatal(err)
			}
			reserved := 0.0
			for row := imageRow; row < textRow-1; row++ {
				h, err := f.GetRowHeight(cfg.SheetName, row)
				if err != nil || h > excelize.MaxRowHeight {
					t.Fatalf("row %d height = %v, %v", row, h, err)
				}
				reserved += h
			}
			picture := float64(height) * 0.75
			if gap := reserved - picture; gap < 0.15*rowHeight-1e-9 {
				t.Errorf("picture of %v points leaves %v points under it in rows %d to %d", picture, gap, imageRow, textRow-2)
			}
		})
	}
}
