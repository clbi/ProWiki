package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

func sample() Table {
	t := Table{Name: "Risks: open/all", Columns: []string{"Key", "Title", "Score", "Due", "Above"}}
	t.Add("P-1", "=HYPERLINK(\"x\")", 12, time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), true)
	t.Add("P-2", "Line 1\nLine <2> & more", 3.5, nil, false)
	return t
}

func TestCSV(t *testing.T) {
	var b bytes.Buffer
	if err := WriteCSV(&b, sample()); err != nil {
		t.Fatal(err)
	}
	want := "\xef\xbb\xbfKey,Title,Score,Due,Above\nP-1,\"'=HYPERLINK(\"\"x\"\")\",12,2027-01-31 00:00,Yes\nP-2,\"Line 1\nLine <2> & more\",3.5,,No\n"
	if b.String() != want {
		t.Fatalf("csv:\n%q", b.String())
	}
}

func TestXLSX(t *testing.T) {
	var b bytes.Buffer
	if err := WriteXLSX(&b, sample(), Table{Name: "Risks: open/all", Columns: []string{"A"}}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		rc, _ := f.Open()
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		files[f.Name] = string(data)
		// Every part must be well-formed XML.
		dec := xml.NewDecoder(bytes.NewReader(data))
		for {
			if _, err := dec.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		if _, ok := files[name]; !ok {
			t.Fatalf("missing %s", name)
		}
	}
	wb := files["xl/workbook.xml"]
	if !strings.Contains(wb, `name="Risks- open-all"`) || !strings.Contains(wb, `name="Risks- open-all 2"`) {
		t.Fatalf("sheet names: %s", wb)
	}
	s := files["xl/worksheets/sheet1.xml"]
	for _, want := range []string{
		`<c r="C2"><v>12</v></c>`,
		`<c r="D2" s="2"><v>46418</v></c>`,
		`<t xml:space="preserve">Line 1` + "\n" + `Line &lt;2&gt; &amp; more</t>`,
		`<c r="C3"><v>3.5</v></c>`,
		`<autoFilter ref="A1:E3"/>`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("sheet lacks %s:\n%s", want, s)
		}
	}
}

func TestColName(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 27: "AB", 701: "ZZ", 702: "AAA"} {
		if got := colName(i); got != want {
			t.Fatalf("colName(%d) = %s, want %s", i, got, want)
		}
	}
}
