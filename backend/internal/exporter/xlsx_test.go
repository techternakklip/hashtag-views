package exporter

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"meta-hashtag-views/internal/domain"
)

// xlsxCell is a cell as the sheet XML stores it.
type xlsxCell struct {
	Ref    string `xml:"r,attr"`
	Style  string `xml:"s,attr"`
	Type   string `xml:"t,attr"`
	Value  string `xml:"v"`
	Inline string `xml:"is>t"`
}

type xlsxSheet struct {
	Pane struct {
		YSplit string `xml:"ySplit,attr"`
		State  string `xml:"state,attr"`
	} `xml:"sheetViews>sheetView>pane"`
	Cols []struct {
		Width string `xml:"width,attr"`
	} `xml:"cols>col"`
	Rows []struct {
		Ref   string     `xml:"r,attr"`
		Cells []xlsxCell `xml:"c"`
	} `xml:"sheetData>row"`
	AutoFilter struct {
		Ref string `xml:"ref,attr"`
	} `xml:"autoFilter"`
}

// openXLSX unzips the workbook, checks every part is well-formed XML, and
// parses the one sheet.
func openXLSX(t *testing.T, payload []byte) (xlsxSheet, map[string]string) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	parts := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = string(body)
		dec := xml.NewDecoder(bytes.NewReader(body))
		for {
			if _, err := dec.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s is not well-formed XML: %v", f.Name, err)
			}
		}
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml", "xl/worksheets/sheet1.xml"} {
		if _, ok := parts[name]; !ok {
			t.Fatalf("missing part %s", name)
		}
	}
	var sheet xlsxSheet
	if err := xml.Unmarshal([]byte(parts["xl/worksheets/sheet1.xml"]), &sheet); err != nil {
		t.Fatal(err)
	}
	return sheet, parts
}

func cellsByRef(sheet xlsxSheet) map[string]xlsxCell {
	out := map[string]xlsxCell{}
	for _, row := range sheet.Rows {
		for _, c := range row.Cells {
			out[c.Ref] = c
		}
	}
	return out
}

func TestXLSXHasAFrozenBoldHeaderAFilterAndTypedCells(t *testing.T) {
	views, likes := int64(1_700_000), int64(320)
	payload, err := ToXLSX([]domain.VideoViewRow{
		{
			Platform: domain.PlatformFacebook, Hashtag: "starwars", VideoID: "v1", ViewsCount: &views,
			ViewsSource: "facebook_label", MediaType: "reel", AuthorName: "=cmd|' /C calc'!A0 & <Fans>",
			PublishedAt: "2026-12-18T12:00:00Z", Permalink: "https://www.facebook.com/reel/v1/",
			LikesCount: &likes, LastFetchedAt: "not a time", Caption: "Baris 1\nBaris 2 \x01 #StarWars",
		},
		{Platform: domain.PlatformFacebook, Hashtag: "starwars", VideoID: "v2", ViewsSource: "unavailable"},
	})
	if err != nil {
		t.Fatal(err)
	}
	sheet, parts := openXLSX(t, payload)
	cells := cellsByRef(sheet)

	if len(sheet.Rows) != 3 || sheet.AutoFilter.Ref != "A1:M3" {
		t.Errorf("rows %d, filter %q; want header + 2 rows, filter A1:M3", len(sheet.Rows), sheet.AutoFilter.Ref)
	}
	if sheet.Pane.YSplit != "1" || sheet.Pane.State != "frozen" || len(sheet.Cols) != 13 {
		t.Errorf("pane %+v, %d cols; want the header row frozen and 13 set widths", sheet.Pane, len(sheet.Cols))
	}
	if !strings.Contains(parts["xl/workbook.xml"], `'Video'!$A$1:$M$3`) {
		t.Errorf("workbook has no filter range: %s", parts["xl/workbook.xml"])
	}
	if h := cells["D1"]; h.Inline != "Views" || h.Style != "1" {
		t.Errorf("header D1 = %+v, want bold Views", h)
	}
	if c := cells["D2"]; c.Type != "" || c.Value != "1700000" || c.Style != "2" {
		t.Errorf("views D2 = %+v, want the number 1700000 shown as 1,234", c)
	}
	if c := cells["H2"]; c.Style != "3" || c.Value != "46374.500000" {
		t.Errorf("posted H2 = %+v, want 2026-12-18 12:00 as an Excel date", c)
	}
	if c := cells["L2"]; c.Type != "inlineStr" || c.Inline != "not a time" {
		t.Errorf("checked L2 = %+v, want text kept when it is not a time", c)
	}
	if c := cells["G2"]; c.Type != "inlineStr" || c.Inline != "=cmd|' /C calc'!A0 & <Fans>" {
		t.Errorf("owner G2 = %+v, want the text as is, never a formula", c)
	}
	if c := cells["M2"]; c.Inline != "Baris 1 Baris 2 \uFFFD #StarWars" {
		t.Errorf("caption M2 = %q, want one line with the control character replaced", c.Inline)
	}
	if _, ok := cells["D3"]; ok {
		t.Errorf("views D3 = %+v, want an empty cell for views never read", cells["D3"])
	}
}

func TestAggregateXLSXHasTheCheckHistory(t *testing.T) {
	payload, err := ToAggregateXLSX([]domain.AggregateSnapshot{
		{ID: 7, Platform: domain.PlatformTikTok, Hashtag: "kuliner", TotalVideos: 120, TotalViews: 9_876_543, Source: "tiktok_web", CapturedAt: "2026-12-18T00:00:00Z"},
	})
	if err != nil {
		t.Fatal(err)
	}
	sheet, parts := openXLSX(t, payload)
	cells := cellsByRef(sheet)

	if !strings.Contains(parts["xl/workbook.xml"], `<sheet name="Riwayat"`) || sheet.AutoFilter.Ref != "A1:G2" {
		t.Errorf("sheet %s, filter %q", parts["xl/workbook.xml"], sheet.AutoFilter.Ref)
	}
	if c := cells["E2"]; c.Value != "9876543" || c.Style != "2" {
		t.Errorf("total views E2 = %+v", c)
	}
	if c := cells["G2"]; c.Value != "46374.000000" || c.Style != "3" {
		t.Errorf("captured G2 = %+v", c)
	}
}

func TestAnEmptyExportIsJustTheHeader(t *testing.T) {
	payload, err := ToXLSX(nil)
	if err != nil {
		t.Fatal(err)
	}
	sheet, _ := openXLSX(t, payload)
	if len(sheet.Rows) != 1 || sheet.AutoFilter.Ref != "A1:M1" {
		t.Errorf("rows %d, filter %q; want the header alone", len(sheet.Rows), sheet.AutoFilter.Ref)
	}
}

func TestColumnNames(t *testing.T) {
	for i, want := range map[int]string{0: "A", 12: "M", 25: "Z", 26: "AA", 27: "AB", 701: "ZZ", 702: "AAA"} {
		if got := columnName(i); got != want {
			t.Errorf("columnName(%d) = %s, want %s", i, got, want)
		}
	}
}
