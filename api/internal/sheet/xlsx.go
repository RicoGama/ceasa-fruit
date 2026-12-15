// Package sheet lê planilhas do Excel (.xlsx/.xlsm) sem carregar tudo na
// memória: percorre a primeira aba linha a linha e para quando os dados
// acabam. Planilhas de mapa costumam vir "formatadas até a linha 1 milhão"
// (dezenas de MB de linhas vazias), e o que interessa são as primeiras dezenas.
//
// Lê só valores (o resultado das fórmulas já calculado pelo Excel); não roda
// macro nenhuma.
package sheet

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

// ErrNotXLSX: o arquivo não é uma planilha .xlsx/.xlsm.
var ErrNotXLSX = errors.New("not an xlsx file")

// Options: limites da leitura.
type Options struct {
	MaxRows   int // linhas com dados (padrão 2000)
	MaxCols   int // colunas (padrão 200)
	StopEmpty int // para depois de tantas linhas seguidas sem valor (padrão 300)
}

// ReadXLSX devolve as linhas da primeira aba: rows[i][j] é a célula da linha
// i+1, coluna j (A = 0). Células vazias são "".
func ReadXLSX(r io.ReaderAt, size int64, opt Options) ([][]string, error) {
	if opt.MaxRows == 0 {
		opt.MaxRows = 2000
	}
	if opt.MaxCols == 0 {
		opt.MaxCols = 200
	}
	if opt.StopEmpty == 0 {
		opt.StopEmpty = 300
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, ErrNotXLSX
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	sheetPath, err := firstSheet(files)
	if err != nil {
		return nil, err
	}
	shared, err := sharedStrings(files["xl/sharedStrings.xml"])
	if err != nil {
		return nil, err
	}
	f := files[sheetPath]
	if f == nil {
		return nil, ErrNotXLSX
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return readRows(rc, shared, opt)
}

func firstSheet(files map[string]*zip.File) (string, error) {
	var wb struct {
		Sheets []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := decodeFile(files["xl/workbook.xml"], &wb); err != nil || len(wb.Sheets) == 0 {
		return "", ErrNotXLSX
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := decodeFile(files["xl/_rels/workbook.xml.rels"], &rels); err != nil {
		return "xl/worksheets/sheet1.xml", nil
	}
	for _, rel := range rels.Rels {
		if rel.ID == wb.Sheets[0].ID {
			t := rel.Target
			if strings.HasPrefix(t, "/") {
				return strings.TrimPrefix(t, "/"), nil
			}
			return path.Join("xl", t), nil
		}
	}
	return "xl/worksheets/sheet1.xml", nil
}

func decodeFile(f *zip.File, v any) error {
	if f == nil {
		return ErrNotXLSX
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return xml.NewDecoder(rc).Decode(v)
}

// sharedStrings: os textos da planilha (as células guardam o índice).
func sharedStrings(f *zip.File) ([]string, error) {
	if f == nil {
		return nil, nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	d := xml.NewDecoder(rc)
	var out []string
	var cur strings.Builder
	inT, inSI := false, false
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("shared strings: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				inT = inSI
			case "rPh": // guia fonético (japonês): não é texto da célula
				if err := d.Skip(); err != nil {
					return nil, err
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				out = append(out, cur.String())
				inSI = false
			case "t":
				inT = false
			}
		case xml.CharData:
			if inT {
				cur.Write(t)
			}
		}
	}
}

func readRows(r io.Reader, shared []string, opt Options) ([][]string, error) {
	d := xml.NewDecoder(r)
	var rows [][]string
	empty := 0
	var row []string
	var rowNum int
	var cellCol int
	var cellType string
	var val strings.Builder
	inV, inRow, rowHasValue := false, false, false
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("sheet: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				inRow, rowHasValue, row = true, false, nil
				rowNum = len(rows) + 1
				if n, err := strconv.Atoi(attr(t, "r")); err == nil {
					rowNum = n
				}
			case "c":
				cellType = attr(t, "t")
				cellCol = colIndex(attr(t, "r"), len(row))
				val.Reset()
			case "v", "t":
				inV = inRow
			case "f": // a fórmula: o valor calculado vem em <v>
				if err := d.Skip(); err != nil {
					return nil, err
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v", "t":
				inV = false
			case "c":
				v := val.String()
				if cellType == "s" {
					if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && i >= 0 && i < len(shared) {
						v = shared[i]
					}
				}
				if v != "" && cellCol >= 0 && cellCol < opt.MaxCols {
					for len(row) <= cellCol {
						row = append(row, "")
					}
					row[cellCol] = v
					if strings.TrimSpace(v) != "" {
						rowHasValue = true
					}
				}
			case "row":
				inRow = false
				if !rowHasValue {
					empty++
					if empty >= opt.StopEmpty && len(rows) > 0 {
						return trim(rows), nil
					}
					continue
				}
				empty = 0
				for len(rows) < rowNum-1 { // linhas vazias no meio continuam no lugar
					rows = append(rows, nil)
				}
				rows = append(rows, row)
				if len(rows) >= opt.MaxRows {
					return trim(rows), nil
				}
			}
		case xml.CharData:
			if inV {
				val.Write(t)
			}
		}
	}
	return trim(rows), nil
}

func trim(rows [][]string) [][]string {
	for len(rows) > 0 && len(rows[len(rows)-1]) == 0 {
		rows = rows[:len(rows)-1]
	}
	return rows
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// colIndex: "C12" → 2. Sem referência, a próxima coluna.
func colIndex(ref string, next int) int {
	n := 0
	i := 0
	for ; i < len(ref); i++ {
		c := ref[i]
		if c < 'A' || c > 'Z' {
			break
		}
		n = n*26 + int(c-'A'+1)
	}
	if i == 0 {
		return next
	}
	return n - 1
}

// ColName: 2 → "C" (para mensagens).
func ColName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}
