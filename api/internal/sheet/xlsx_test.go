package sheet

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
)

func TestReadXLSXSharedStringsAndStop(t *testing.T) {
	files := map[string]string{
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="A" sheetId="1" r:id="rId9"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId9" Target="worksheets/plan.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>COD</t></si><si><r><t>HF.</t></r><r><t>MAÇÃ</t></r><rPh><t>x</t></rPh></si></sst>`,
		"xl/worksheets/plan.xml": `<worksheet><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1"><f>SUM(1,2)</f><v>3</v></c></row>` +
			`<row r="3"><c r="B3" t="s"><v>1</v></c></row>` +
			`<row r="4" s="2"><c r="A4" s="2"/></row><row r="5"><c r="A5" s="2"/></row>` +
			`<row r="9"><c r="A9"><v>9</v></c></row>` +
			`</sheetData></worksheet>`,
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, _ := zw.Create(n)
		_, _ = io.WriteString(w, c)
	}
	_ = zw.Close()
	rows, err := ReadXLSX(bytes.NewReader(buf.Bytes()), int64(buf.Len()), Options{StopEmpty: 2})
	if err != nil {
		t.Fatal(err)
	}
	// Linha 2 vazia fica no lugar; para depois de 2 linhas vazias seguidas (a 9 não entra).
	if len(rows) != 3 || rows[0][0] != "COD" || rows[0][2] != "3" || rows[1] != nil || rows[2][1] != "HF.MAÇÃ" {
		t.Fatalf("%q", rows)
	}
	if _, err := ReadXLSX(bytes.NewReader([]byte("x")), 1, Options{}); err != ErrNotXLSX {
		t.Fatalf("not xlsx: %v", err)
	}
	if ColName(0) != "A" || ColName(25) != "Z" || ColName(26) != "AA" {
		t.Fatal(ColName(26))
	}
}
