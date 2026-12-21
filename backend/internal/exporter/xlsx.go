package exporter

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"meta-hashtag-views/internal/domain"
)

// An .xlsx file is a zip of XML parts. This writer makes the smallest
// workbook Excel opens without a repair prompt: one sheet, a bold header row
// that stays in view when scrolling, a filter on every column, set column
// widths, numbers stored as numbers (shown as 1,234) and times as Excel
// dates. Text cells are inline strings, never formulas, so a caption that
// starts with "=" stays text.

// XLSXContentType is the media type of an .xlsx file.
const XLSXContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// maxCellText is the most characters an Excel cell holds.
const maxCellText = 32767

type cellKind int

const (
	cellText cellKind = iota
	cellNumber
	cellTime
	cellEmpty
)

type cell struct {
	kind cellKind
	text string
	num  int64
	at   time.Time
}

func textCell(s string) cell { return cell{kind: cellText, text: s} }

func numberCell(n int64) cell { return cell{kind: cellNumber, num: n} }

func optionalNumberCell(n *int64) cell {
	if n == nil {
		return cell{kind: cellEmpty}
	}
	return numberCell(*n)
}

// timeCell is an Excel date for an RFC 3339 time, text for anything else,
// and empty for "".
func timeCell(s string) cell {
	if s == "" {
		return cell{kind: cellEmpty}
	}
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return textCell(s)
	}
	return cell{kind: cellTime, at: at}
}

type column struct {
	title string
	width float64
}

type sheet struct {
	name    string
	columns []column
	rows    [][]cell
}

// ToXLSX is the per-video export as a workbook: the CSV's data, with
// readable headers.
func ToXLSX(videos []domain.VideoViewRow) ([]byte, error) {
	s := sheet{name: "Video", columns: []column{
		{"Platform", 11}, {"Hashtag", 18}, {"ID Video", 22}, {"Views", 14}, {"Sumber Views", 18},
		{"Jenis", 9}, {"Pemilik", 26}, {"Diposting (UTC)", 18}, {"Link", 48}, {"Likes", 11},
		{"Komentar", 11}, {"Terakhir Dicek (UTC)", 20}, {"Caption", 70},
	}}
	for _, v := range videos {
		s.rows = append(s.rows, []cell{
			textCell(string(v.Platform)), textCell(v.Hashtag), textCell(v.VideoID),
			optionalNumberCell(v.ViewsCount), textCell(v.ViewsSource), textCell(v.MediaType),
			textCell(v.AuthorName), timeCell(v.PublishedAt), textCell(v.Permalink),
			optionalNumberCell(v.LikesCount), optionalNumberCell(v.CommentsCount),
			timeCell(v.LastFetchedAt), textCell(compactNewlines(v.Caption)),
		})
	}
	return s.write()
}

// ToAggregateXLSX is TikTok's check history as a workbook.
func ToAggregateXLSX(snapshots []domain.AggregateSnapshot) ([]byte, error) {
	s := sheet{name: "Riwayat", columns: []column{
		{"ID", 8}, {"Platform", 11}, {"Hashtag", 18}, {"Total Video", 13}, {"Total Views", 16},
		{"Sumber", 18}, {"Diambil (UTC)", 18},
	}}
	for _, snap := range snapshots {
		s.rows = append(s.rows, []cell{
			numberCell(snap.ID), textCell(string(snap.Platform)), textCell(snap.Hashtag),
			numberCell(snap.TotalVideos), numberCell(snap.TotalViews), textCell(snap.Source),
			timeCell(snap.CapturedAt),
		})
	}
	return s.write()
}

// Cell styles, by their index in styles.xml's cellXfs.
const (
	styleDefault = 0
	styleHeader  = 1
	styleNumber  = 2
	styleTime    = 3
)

const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<numFmts count="1"><numFmt numFmtId="164" formatCode="yyyy-mm-dd hh:mm"/></numFmts>
<fonts count="2"><font><sz val="11"/><name val="Calibri"/><family val="2"/></font><font><b/><sz val="11"/><name val="Calibri"/><family val="2"/></font></fonts>
<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFE5E7EB"/><bgColor indexed="64"/></patternFill></fill></fills>
<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="4">
<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
<xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/>
<xf numFmtId="3" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
</cellXfs>
<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`

const contentTypesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`

const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`

const workbookRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

func (s sheet) write() ([]byte, error) {
	lastCol := columnName(len(s.columns) - 1)
	lastRow := len(s.rows) + 1
	filterRef := fmt.Sprintf("A1:%s%d", lastCol, lastRow)

	var workbook strings.Builder
	workbook.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	workbook.WriteString(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	fmt.Fprintf(&workbook, `<sheets><sheet name="%s" sheetId="1" r:id="rId1"/></sheets>`, escapeXML(s.name))
	fmt.Fprintf(&workbook, `<definedNames><definedName name="_xlnm._FilterDatabase" localSheetId="0" hidden="1">'%s'!$A$1:$%s$%d</definedName></definedNames>`,
		escapeXML(s.name), lastCol, lastRow)
	workbook.WriteString(`</workbook>`)

	var ws bytes.Buffer
	ws.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	ws.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	ws.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
	ws.WriteString(`<sheetFormatPr defaultRowHeight="15"/><cols>`)
	for i, c := range s.columns {
		fmt.Fprintf(&ws, `<col min="%d" max="%d" width="%s" customWidth="1"/>`, i+1, i+1, strconv.FormatFloat(c.width, 'f', -1, 64))
	}
	ws.WriteString(`</cols><sheetData>`)
	header := make([]cell, len(s.columns))
	for i, c := range s.columns {
		header[i] = textCell(c.title)
	}
	writeRow(&ws, 1, header, styleHeader)
	for i, row := range s.rows {
		writeRow(&ws, i+2, row, styleDefault)
	}
	fmt.Fprintf(&ws, `</sheetData><autoFilter ref="%s"/></worksheet>`, filterRef)

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	parts := []struct {
		name string
		body []byte
	}{
		{"[Content_Types].xml", []byte(contentTypesXML)},
		{"_rels/.rels", []byte(rootRelsXML)},
		{"xl/workbook.xml", []byte(workbook.String())},
		{"xl/_rels/workbook.xml.rels", []byte(workbookRelsXML)},
		{"xl/styles.xml", []byte(stylesXML)},
		{"xl/worksheets/sheet1.xml", ws.Bytes()},
	}
	for _, p := range parts {
		f, err := zw.Create(p.name)
		if err != nil {
			return nil, err
		}
		if _, err := f.Write(p.body); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// writeRow writes one row. textStyle styles its text cells; numbers and
// times always get their own format.
func writeRow(buf *bytes.Buffer, r int, cells []cell, textStyle int) {
	fmt.Fprintf(buf, `<row r="%d">`, r)
	for i, c := range cells {
		ref := columnName(i) + strconv.Itoa(r)
		switch c.kind {
		case cellEmpty:
			continue
		case cellNumber:
			fmt.Fprintf(buf, `<c r="%s" s="%d"><v>%d</v></c>`, ref, styleNumber, c.num)
		case cellTime:
			fmt.Fprintf(buf, `<c r="%s" s="%d"><v>%s</v></c>`, ref, styleTime, strconv.FormatFloat(excelSerial(c.at), 'f', 6, 64))
		default:
			if c.text == "" {
				continue
			}
			fmt.Fprintf(buf, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, textStyle, escapeXML(truncateCell(c.text)))
		}
	}
	buf.WriteString(`</row>`)
}

// excelSerial is t as Excel's date number in UTC: days since 1899-12-30.
func excelSerial(t time.Time) float64 {
	return float64(t.UTC().Unix())/86400 + 25569
}

// columnName is the letter of the 0-based column i: A, B, ... Z, AA.
func columnName(i int) string {
	name := ""
	for i++; i > 0; i = (i - 1) / 26 {
		name = string(rune('A'+(i-1)%26)) + name
	}
	return name
}

func truncateCell(s string) string {
	if utf8.RuneCountInString(s) <= maxCellText {
		return s
	}
	return string([]rune(s)[:maxCellText])
}

// escapeXML escapes text for an XML element or attribute. Characters XML
// cannot hold (most control characters) become U+FFFD.
func escapeXML(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
