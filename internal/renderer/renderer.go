package renderer

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/HituziANDO/md2xls/internal/config"
	"github.com/HituziANDO/md2xls/internal/parser"
	"github.com/nfnt/resize"
	"github.com/xuri/excelize/v2"

	"archive/zip"
	"encoding/xml"
)

const cellWidth = 20

// pointsPerPixel converts a picture's pixels, drawn at 96 per inch, to the
// points of row heights, 72 per inch.
const pointsPerPixel = 0.75

var httpRegex = regexp.MustCompile(`^https?://`)

// Renderer converts parsed Markdown components to an Excel file.
type Renderer struct {
	cfg config.Config
}

func New(cfg config.Config) *Renderer {
	return &Renderer{cfg: cfg}
}

type Sheet struct {
	Name       string
	Source     string
	Components []parser.Component
}

// Render writes one parsed Markdown document to the configured sheet.
func (r *Renderer) Render(components []parser.Component) error {
	if len(r.cfg.Sources) != 1 {
		return fmt.Errorf("Render requires exactly one source")
	}
	return r.RenderSheets([]Sheet{{Name: r.cfg.SheetName, Source: r.cfg.Sources[0], Components: components}})
}

// RenderSheets writes the worksheets in order and saves the workbook once.
func (r *Renderer) RenderSheets(sheets []Sheet) error {
	cfg := r.cfg
	if err := cfg.Validate(); err != nil {
		return err
	}
	if len(sheets) == 0 {
		return fmt.Errorf("at least one worksheet is required")
	}
	f := excelize.NewFile()
	defer f.Close()
	stylist := NewStylist(f, cfg)
	for i, sheet := range sheets {
		var err error
		if i == 0 {
			err = f.SetSheetName("Sheet1", sheet.Name)
		} else {
			_, err = f.NewSheet(sheet.Name)
		}
		if err != nil {
			return fmt.Errorf("create sheet %q: %w", sheet.Name, err)
		}
		if err := renderSheet(f, stylist, sheet); err != nil {
			return fmt.Errorf("render %q: %w", sheet.Source, err)
		}
	}

	// Create output directory if needed
	if dir := filepath.Dir(cfg.Dst); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
	}

	if err := f.SaveAs(cfg.Dst); err != nil {
		return fmt.Errorf("save file: %w", err)
	}

	// Set workbook window size (excelize has no public API for this)
	if err := setWorkbookWindowSize(cfg.Dst, 19200, 28800); err != nil { // 960x1440
		return fmt.Errorf("set window size: %w", err)
	}

	return nil
}

func renderSheet(f *excelize.File, stylist *Stylist, sheet Sheet) error {
	cfg := stylist.cfg
	srcDir := filepath.Dir(sheet.Source)
	sheetName := sheet.Name
	// Set column widths for A-ZZ
	if err := f.SetColWidth(sheetName, "A", "ZZ", cellWidth); err != nil {
		return fmt.Errorf("set column width: %w", err)
	}

	if err := applyColumnWidths(f, sheetName, cfg.ColumnWidths); err != nil {
		return err
	}
	if err := applyPrintOptions(f, sheetName, cfg.Print); err != nil {
		return err
	}

	// Hide gridlines
	showGridLines := false
	if err := f.SetSheetView(sheetName, 0, &excelize.ViewOptions{
		ShowGridLines: &showGridLines,
	}); err != nil {
		return fmt.Errorf("set sheet view: %w", err)
	}

	var tmpDirs []string
	defer func() {
		for _, dir := range tmpDirs {
			os.RemoveAll(dir)
		}
	}()
	rowCur := 1
	for _, comp := range sheet.Components {
		cellName, err := excelize.JoinCellName("A", rowCur)
		if err != nil {
			return fmt.Errorf("join cell name: %w", err)
		}

		switch c := comp.(type) {
		case parser.H1:
			rowCur, err = renderH1(f, sheetName, stylist, cellName, rowCur, c, cfg.HeadingNumber)
		case parser.H2:
			rowCur, err = renderH2(f, sheetName, stylist, cellName, rowCur, c, cfg.HeadingNumber)
		case parser.H3:
			rowCur, err = renderH3(f, sheetName, stylist, cellName, rowCur, c, cfg.HeadingNumber)
		case parser.H4:
			rowCur, err = renderH4(f, sheetName, stylist, cellName, rowCur, c, cfg.HeadingNumber)
		case parser.H5:
			rowCur, err = renderH5(f, sheetName, stylist, cellName, rowCur, c)
		case parser.H6:
			rowCur, err = renderH6(f, sheetName, stylist, cellName, rowCur, c)
		case *parser.Table:
			rowCur, err = renderTable(f, sheetName, stylist, rowCur, c, cfg.TableMergeThreshold)
		case parser.Image:
			var tmpDir string
			rowCur, tmpDir, err = renderImage(f, sheetName, cellName, rowCur, c, srcDir, cfg.Images)
			if tmpDir != "" {
				tmpDirs = append(tmpDirs, tmpDir)
			}
		case *parser.Code:
			rowCur, err = renderCode(f, sheetName, stylist, rowCur, c)
		case parser.List:
			rowCur, err = renderList(f, sheetName, stylist, rowCur, c)
		case parser.Blockquote:
			rowCur, err = renderBlockquote(f, sheetName, stylist, rowCur, c)
		case parser.HorizontalRule:
			rowCur, err = renderHR(f, sheetName, stylist, rowCur)
		case parser.PlainText:
			rowCur, err = renderPlainText(f, sheetName, stylist, rowCur, c, cfg.MaxNumOfCharactersPerLine)
		default:
			rowCur++
		}

		if err != nil {
			return fmt.Errorf("render %s at line %d: %w", comp.Type(), rowCur, err)
		}
	}

	return nil
}

func renderH3(f *excelize.File, sheetName string, stylist *Stylist, cellName string, row int, h parser.H3, headingNumber bool) (int, error) {
	style, err := stylist.H3Style()
	if err != nil {
		return row, err
	}
	text := h.Text
	if headingNumber {
		text = fmt.Sprintf("%d.%d.%d. %s", h.Chapter, h.Section, h.Term, h.Text)
	}
	f.SetCellValue(sheetName, cellName, text)
	f.SetCellStyle(sheetName, cellName, cellName, style)
	return row + 1, nil
}

func renderH4(f *excelize.File, sheetName string, stylist *Stylist, cellName string, row int, h parser.H4, headingNumber bool) (int, error) {
	style, err := stylist.H4Style()
	if err != nil {
		return row, err
	}
	text := h.Text
	if headingNumber {
		text = fmt.Sprintf("%d.%d.%d.%d. %s", h.Chapter, h.Section, h.Term, h.Item, h.Text)
	}
	f.SetCellValue(sheetName, cellName, text)
	f.SetCellStyle(sheetName, cellName, cellName, style)
	return row + 1, nil
}

func renderH5(f *excelize.File, sheetName string, stylist *Stylist, cellName string, row int, h parser.H5) (int, error) {
	style, err := stylist.H5Style()
	if err != nil {
		return row, err
	}
	f.SetCellValue(sheetName, cellName, h.Text)
	f.SetCellStyle(sheetName, cellName, cellName, style)
	return row + 1, nil
}

func renderH6(f *excelize.File, sheetName string, stylist *Stylist, cellName string, row int, h parser.H6) (int, error) {
	style, err := stylist.H6Style()
	if err != nil {
		return row, err
	}
	f.SetCellValue(sheetName, cellName, h.Text)
	f.SetCellStyle(sheetName, cellName, cellName, style)
	return row + 1, nil
}

func renderH1(f *excelize.File, sheetName string, stylist *Stylist, cellName string, row int, h parser.H1, headingNumber bool) (int, error) {
	style, err := stylist.H1Style()
	if err != nil {
		return row, err
	}
	text := h.Text
	if headingNumber {
		text = fmt.Sprintf("%d. %s", h.Chapter, h.Text)
	}
	f.SetCellValue(sheetName, cellName, text)
	f.SetCellStyle(sheetName, cellName, cellName, style)
	return row + 1, nil
}

func renderH2(f *excelize.File, sheetName string, stylist *Stylist, cellName string, row int, h parser.H2, headingNumber bool) (int, error) {
	style, err := stylist.H2Style()
	if err != nil {
		return row, err
	}
	text := h.Text
	if headingNumber {
		text = fmt.Sprintf("%d.%d. %s", h.Chapter, h.Section, h.Text)
	}
	f.SetCellValue(sheetName, cellName, text)
	vcell, _ := excelize.JoinCellName("H", row)
	f.SetCellStyle(sheetName, cellName, vcell, style)
	return row + 1, nil
}

func renderTable(f *excelize.File, sheetName string, stylist *Stylist, row int, table *parser.Table, mergeThreshold int) (int, error) {
	maxBytes := table.MaxColDataBytes()

	colNum := 1
	colOffset := 0

	// Header row
	for i, cell := range table.Header {
		align := "center"
		if i < len(table.Alignments) {
			align = table.Alignments[i]
		}
		hdrStyle, err := stylist.TableHeaderStyleAligned(align)
		if err != nil {
			return row, err
		}

		colName, _ := excelize.ColumnNumberToName(colNum + colOffset)
		cellName, _ := excelize.JoinCellName(colName, row)
		if i < len(table.HeaderRichText) && hasRichFormatting(table.HeaderRichText[i]) {
			f.SetCellRichText(sheetName, cellName, toRichTextRuns(table.HeaderRichText[i], stylist.cfg))
		} else {
			f.SetCellValue(sheetName, cellName, cell)
		}

		if i < len(maxBytes) && maxBytes[i] > mergeThreshold {
			colName2, _ := excelize.ColumnNumberToName(colNum + colOffset + 1)
			cellName2, _ := excelize.JoinCellName(colName2, row)
			f.MergeCell(sheetName, cellName, cellName2)
			f.SetCellStyle(sheetName, cellName, cellName2, hdrStyle)
			colOffset++
		} else {
			f.SetCellStyle(sheetName, cellName, cellName, hdrStyle)
		}
		colOffset++
	}
	row++

	// Data rows
	for ri, rows := range table.Data {
		colOffset = 0
		// A row with a merged cell gets a height estimated from its own cells:
		// a merged cell spans two columns, any other cell one.
		lines, hasMerged := 0, false
		for i, cell := range rows {
			align := "center"
			if i < len(table.Alignments) {
				align = table.Alignments[i]
			}

			colName, _ := excelize.ColumnNumberToName(colNum + colOffset)
			cellName, _ := excelize.JoinCellName(colName, row)
			if ri < len(table.DataRichText) && i < len(table.DataRichText[ri]) && hasRichFormatting(table.DataRichText[ri][i]) {
				f.SetCellRichText(sheetName, cellName, toRichTextRuns(table.DataRichText[ri][i], stylist.cfg))
			} else {
				f.SetCellValue(sheetName, cellName, cell)
			}

			if i < len(maxBytes) && maxBytes[i] > mergeThreshold {
				mrgStyle, err := stylist.TableMergeCellStyleAligned(align)
				if err != nil {
					return row, err
				}
				colName2, _ := excelize.ColumnNumberToName(colNum + colOffset + 1)
				cellName2, _ := excelize.JoinCellName(colName2, row)
				f.MergeCell(sheetName, cellName, cellName2)
				f.SetCellStyle(sheetName, cellName, cellName2, mrgStyle)
				hasMerged = true
				lines = max(lines, len(cell)/cellWidth, strings.Count(cell, "\n")+1)
				colOffset++
			} else {
				cStyle, err := stylist.TableCellStyleAligned(align)
				if err != nil {
					return row, err
				}
				f.SetCellStyle(sheetName, cellName, cellName, cStyle)
				lines = max(lines, strings.Count(cell, "\n")+1+len(cell)/cellWidth)
			}
			colOffset++
		}
		if hasMerged {
			h, err := f.GetRowHeight(sheetName, row)
			if err != nil {
				return row, err
			}
			if err := f.SetRowHeight(sheetName, row, min(h*float64(lines), excelize.MaxRowHeight)); err != nil {
				return row, fmt.Errorf("set table row height: %w", err)
			}
		}
		row++
	}

	return row, nil
}

func renderImage(f *excelize.File, sheetName string, cellName string, row int, img parser.Image, srcDir string, opts config.ImageOptions) (int, string, error) {
	var tmpDir string
	fail := func(err error) (int, string, error) {
		if opts.LocalOnly || opts.Missing == "error" {
			return row, tmpDir, fmt.Errorf("image %q: %w", img.Path, err)
		}
		fmt.Fprintf(os.Stderr, "warning: failed to load image %s: %v\n", img.Path, err)
		return row + 1, tmpDir, nil
	}

	var data []byte
	var err error
	if opts.LocalOnly {
		data, err = localImage(img.Path, srcDir)
	} else {
		imgPath := filepath.Join(srcDir, img.Path)
		if httpRegex.MatchString(img.Path) {
			imgPath, tmpDir, err = fetchImage(img.Path)
		}
		if err == nil {
			data, err = os.ReadFile(imgPath)
		}
	}
	if err != nil {
		return fail(err)
	}

	oriImg, format, err := image.Decode(bytes.NewReader(data))
	zoom := 1.0
	if err == image.ErrFormat && isSVG(data) {
		// Reading SVG from stdin keeps the image self-contained, including embedded screenshots.
		args := []string{"--format=png"}
		if opts.SVGZoom > 1 {
			zoom = opts.SVGZoom
			args = append(args, "--zoom="+strconv.FormatFloat(zoom, 'f', -1, 64))
		}
		cmd := exec.Command("rsvg-convert", args...)
		cmd.Stdin = bytes.NewReader(data)
		pngData, renderErr := cmd.Output()
		if renderErr != nil {
			return fail(fmt.Errorf("render SVG with rsvg-convert: %w", renderErr))
		}
		data = pngData
		oriImg, format, err = image.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return fail(err)
	}
	rect := oriImg.Bounds()
	// A zoomed SVG keeps the display size of its unzoomed rendering, which
	// rsvg-convert rounds up as it does the zoomed size.
	pixelW, pixelH := rect.Dx(), rect.Dy()
	nominalW, nominalH := pixelW, pixelH
	if zoom > 1 {
		nominalW = int(math.Ceil(float64(pixelW)/zoom - 1e-9))
		nominalH = int(math.Ceil(float64(pixelH)/zoom - 1e-9))
	}
	oriW, oriH := float64(nominalW), float64(nominalH)
	scale := 1.0
	if oriH > 409 {
		scale = 409 / oriH
	}
	// Rounding can put oriH*scale just over 409 (529 px gives 409.00000000000006), which SetRowHeight rejects.
	w, h := oriW*scale, min(oriH*scale, excelize.MaxRowHeight)
	if err := f.SetRowHeight(sheetName, row, h); err != nil {
		return row, tmpDir, fmt.Errorf("set row height: %w", err)
	}

	// A picture anchored at its cell with its own size keeps that size in
	// Excel. Anchored at a start and an end cell, it would be stretched to
	// cells that excelize measures otherwise than Excel draws them: excelize
	// takes a row of h points as ceil(h*4/3.4) pixels, Excel draws h*4/3.
	options := &excelize.GraphicOptions{LockAspectRatio: true, Positioning: "oneCell"}
	// Match the legacy display dimensions and padding without rerendering PNG.
	displayWidth, displayHeight := max(1, int(w*1.8)), max(1, int(h*1.8))
	paddingHeight := h / 2
	useOriginalSize := opts.OriginalSize || displayWidth >= nominalW && displayHeight >= nominalH
	if useOriginalSize {
		displayWidth, displayHeight = nominalW, nominalH
		paddingHeight = h / 6
	}
	ext := ".png"
	if format == "png" {
		options.ScaleX = scaleTo(displayWidth, pixelW)
		options.ScaleY = scaleTo(displayHeight, pixelH)
	} else {
		resized := oriImg
		if !useOriginalSize {
			resized = resize.Resize(uint(displayWidth), uint(displayHeight), oriImg, resize.Lanczos3)
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, resized, nil); err != nil {
			return row, tmpDir, fmt.Errorf("encode image: %w", err)
		}
		ext, data = ".jpeg", buf.Bytes()
	}

	// The padding row holds what the picture leaves of the image row and a
	// gap. A shrunk picture, 1.8h pixels (1.35h points) tall, has always had
	// 0.15h points to spare under an image row of h and padding of h/2, so a
	// picture reaching further down keeps that gap.
	paddingHeight = max(paddingHeight, float64(displayHeight)*pointsPerPixel-h+0.15*h)
	// A row holds at most 409 points, so a taller padding takes several
	// rows of the same height.
	paddingRows := int(math.Ceil(paddingHeight / excelize.MaxRowHeight))
	for i := 1; i <= paddingRows; i++ {
		if err := f.SetRowHeight(sheetName, row+i, paddingHeight/float64(paddingRows)); err != nil {
			return row, tmpDir, fmt.Errorf("set padding height: %w", err)
		}
	}
	if err := f.AddPictureFromBytes(sheetName, cellName, &excelize.Picture{
		Extension: ext, File: data, Format: options,
	}); err != nil {
		return row, tmpDir, fmt.Errorf("add picture: %w", err)
	}
	return row + 1 + paddingRows, tmpDir, nil
}

// scaleTo returns the factor that takes a picture of the given pixels to
// the display size. excelize truncates the scaled size, so the factor aims
// half a pixel past the display size.
func scaleTo(display, pixels int) float64 {
	return (float64(display) + 0.5) / float64(pixels)
}

func isSVG(data []byte) bool {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		if root, ok := token.(xml.StartElement); ok {
			return root.Name.Local == "svg" && (root.Name.Space == "" || root.Name.Space == "http://www.w3.org/2000/svg")
		}
	}
}

func localImage(name, dir string) ([]byte, error) {
	// Markdown supplies a filename here, not an escaped URL. Keep literal
	// percent signs and other ordinary filename characters intact.
	if strings.Contains(name, "://") || strings.HasPrefix(strings.ToLower(name), "file:") ||
		strings.Contains(name, `\`) || !filepath.IsLocal(name) {
		return nil, fmt.Errorf("expected a relative image path in the Markdown directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entry, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !entry.Mode().IsRegular() {
		return nil, fmt.Errorf("image must be a regular file")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

func renderCode(f *excelize.File, sheetName string, stylist *Stylist, row int, code *parser.Code) (int, error) {
	style, err := stylist.CodeStyle()
	if err != nil {
		return row, err
	}
	cellName1, _ := excelize.JoinCellName("A", row)
	cellName2, _ := excelize.JoinCellName("H", row+code.RowNum()-1)
	f.MergeCell(sheetName, cellName1, cellName2)
	f.SetCellValue(sheetName, cellName1, code.Text())
	f.SetCellStyle(sheetName, cellName1, cellName2, style)
	return row + code.RowNum(), nil
}

func renderList(f *excelize.File, sheetName string, stylist *Stylist, row int, list parser.List) (int, error) {
	style, err := stylist.ListStyle()
	if err != nil {
		return row, err
	}

	for _, item := range list.Items {
		cellName, _ := excelize.JoinCellName("A", row)

		prefix := strings.Repeat("    ", item.Indent)
		if item.Checked != nil {
			if *item.Checked {
				prefix += "☑ "
			} else {
				prefix += "☐ "
			}
		} else if item.Ordered {
			prefix += fmt.Sprintf("%d. ", item.Number)
		} else {
			prefix += "• "
		}

		if hasRichFormatting(item.RichText) {
			runs := []excelize.RichTextRun{{
				Font: &excelize.Font{Size: stylist.cfg.Text.Size, Family: stylist.cfg.Text.Family},
				Text: prefix,
			}}
			runs = append(runs, toRichTextRuns(item.RichText, stylist.cfg)...)
			f.SetCellRichText(sheetName, cellName, runs)
		} else {
			f.SetCellValue(sheetName, cellName, prefix+item.Text)
		}

		f.SetCellStyle(sheetName, cellName, cellName, style)
		row++
	}

	return row, nil
}

func renderHR(f *excelize.File, sheetName string, stylist *Stylist, row int) (int, error) {
	style, err := stylist.HRStyle()
	if err != nil {
		return row, err
	}
	cellName1, _ := excelize.JoinCellName("A", row)
	cellName2, _ := excelize.JoinCellName("H", row)
	f.SetCellStyle(sheetName, cellName1, cellName2, style)
	f.SetRowHeight(sheetName, row, 8)
	return row + 1, nil
}

func renderBlockquote(f *excelize.File, sheetName string, stylist *Stylist, row int, bq parser.Blockquote) (int, error) {
	style, err := stylist.BlockquoteStyle()
	if err != nil {
		return row, err
	}
	rows := bq.RowNum()
	cellName1, _ := excelize.JoinCellName("A", row)
	cellName2, _ := excelize.JoinCellName("H", row+rows-1)
	f.MergeCell(sheetName, cellName1, cellName2)
	f.SetCellValue(sheetName, cellName1, bq.Text())
	f.SetCellStyle(sheetName, cellName1, cellName2, style)
	return row + rows, nil
}

func hasRichFormatting(segments []parser.RichTextSegment) bool {
	for _, s := range segments {
		if s.Bold || s.Italic || s.Strike || s.Code {
			return true
		}
	}
	return false
}

func toRichTextRuns(segments []parser.RichTextSegment, cfg config.Config) []excelize.RichTextRun {
	return toRichTextRunsWithLink(segments, cfg, false)
}

func toRichTextRunsWithLink(segments []parser.RichTextSegment, cfg config.Config, asLink bool) []excelize.RichTextRun {
	var runs []excelize.RichTextRun
	for _, seg := range segments {
		font := &excelize.Font{
			Size:   cfg.Text.Size,
			Family: cfg.Text.Family,
			Bold:   seg.Bold,
			Italic: seg.Italic,
			Strike: seg.Strike,
		}
		if seg.Code {
			font.Family = cfg.Code.Family
			font.Size = cfg.Code.Size
		}
		if asLink {
			font.Color = "0563C1"
			font.Underline = "single"
		}
		runs = append(runs, excelize.RichTextRun{
			Font: font,
			Text: seg.Text,
		})
	}
	return runs
}

func renderPlainText(f *excelize.File, sheetName string, stylist *Stylist, row int, pt parser.PlainText, maxChars int) (int, error) {
	style, err := stylist.PlainTextStyle()
	if err != nil {
		return row, err
	}

	hasLink := len(pt.Links) > 0

	// Use rich text rendering when formatting exists (preserves bold/italic/etc. across line splits)
	if hasRichFormatting(pt.RichText) {
		chunks := parser.SplitRichTextPer(pt.RichText, maxChars)
		for i, chunk := range chunks {
			cellName, _ := excelize.JoinCellName("A", row)
			f.SetCellRichText(sheetName, cellName, toRichTextRunsWithLink(chunk, stylist.cfg, i == 0 && hasLink))
			f.SetCellStyle(sheetName, cellName, cellName, style)
			if i == 0 && hasLink {
				f.SetCellHyperLink(sheetName, cellName, pt.Links[0].URL, "External")
			}
			row++
		}
		return row, nil
	}

	// Plain text path (no formatting)
	var linkStyle int
	if hasLink {
		linkStyle, err = stylist.HyperlinkStyle()
		if err != nil {
			return row, err
		}
	}

	for i, str := range pt.SplitPer(maxChars) {
		cellName, _ := excelize.JoinCellName("A", row)
		f.SetCellValue(sheetName, cellName, str)

		if i == 0 && hasLink {
			f.SetCellHyperLink(sheetName, cellName, pt.Links[0].URL, "External")
			f.SetCellStyle(sheetName, cellName, cellName, linkStyle)
		} else {
			f.SetCellStyle(sheetName, cellName, cellName, style)
		}
		row++
	}
	return row, nil
}

// fetchImage downloads an image from a URL and returns the local path and the
// temporary directory that was created (so the caller can clean it up later).
func fetchImage(url string) (imgPath string, tmpDir string, err error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("HTTP %d for %s", resp.StatusCode, url)
	}

	tmpDir, err = os.MkdirTemp("", "md2xls-")
	if err != nil {
		return "", "", err
	}

	tmpPath := filepath.Join(tmpDir, path.Base(url))
	out, err := os.Create(tmpPath)
	if err != nil {
		return "", tmpDir, err
	}
	defer out.Close()

	if _, err := io.Copy(out, resp.Body); err != nil {
		return "", tmpDir, err
	}

	return tmpPath, tmpDir, nil
}

// setWorkbookWindowSize rewrites the bookViews/workbookView element in
// xl/workbook.xml inside the given .xlsx file to set windowWidth and
// windowHeight. Excel's default is typically ~16000x8000 twips; larger
// values open the workbook in a bigger window.
func setWorkbookWindowSize(xlsxPath string, width, height int) error {
	// Read the existing zip
	data, err := os.ReadFile(xlsxPath)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}

	// Write a new zip, patching xl/workbook.xml
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}

		if zf.Name == "xl/workbook.xml" {
			content = patchBookViewsXML(content, width, height)
		}

		w, err := zw.CreateHeader(&zf.FileHeader)
		if err != nil {
			return err
		}
		if _, err := w.Write(content); err != nil {
			return err
		}
	}

	if err := zw.Close(); err != nil {
		return err
	}

	return os.WriteFile(xlsxPath, buf.Bytes(), 0o644)
}

// patchBookViewsXML patches windowWidth and windowHeight attributes in the
// workbookView element of xl/workbook.xml.
func patchBookViewsXML(xmlData []byte, width, height int) []byte {
	type workbookView struct {
		XMLName xml.Name   `xml:"workbookView"`
		Attrs   []xml.Attr `xml:",any,attr"`
	}
	type bookViews struct {
		XMLName xml.Name       `xml:"bookViews"`
		Views   []workbookView `xml:"workbookView"`
	}

	// Use simple string replacement to avoid full XML round-trip which
	// could lose namespace prefixes or ordering.
	s := string(xmlData)

	// If windowWidth already exists, replace it
	if strings.Contains(s, "windowWidth=") {
		re := regexp.MustCompile(`windowWidth="[^"]*"`)
		s = re.ReplaceAllString(s, fmt.Sprintf(`windowWidth="%d"`, width))
	} else {
		// Insert before the closing of workbookView
		s = strings.Replace(s, "<workbookView", fmt.Sprintf(`<workbookView windowWidth="%d"`, width), 1)
	}

	if strings.Contains(s, "windowHeight=") {
		re := regexp.MustCompile(`windowHeight="[^"]*"`)
		s = re.ReplaceAllString(s, fmt.Sprintf(`windowHeight="%d"`, height))
	} else {
		s = strings.Replace(s, "<workbookView", fmt.Sprintf(`<workbookView windowHeight="%d"`, height), 1)
	}

	return []byte(s)
}
