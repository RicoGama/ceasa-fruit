// Package bank cuida da lista de instituições financeiras (bancos,
// cooperativas, instituições de pagamento) que as contas bancárias e os
// cheques usam.
//
// A fonte é a Lista de Participantes do STR, publicada pelo Banco Central e
// atualizada todo dia. A migration 00017 já traz uma cópia (o box funciona sem
// internet); o Syncer baixa a lista nova toda semana.
package bank

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// DefaultListURL: a lista oficial do Banco Central.
const DefaultListURL = "https://www.bcb.gov.br/content/estabilidadefinanceira/str1/ParticipantesSTR.csv"

// MinInstitutions: uma lista com menos que isso veio quebrada (a de hoje tem
// quase 500). Melhor manter a antiga do que marcar todo mundo como fora da lista.
const MinInstitutions = 100

// Institution é uma linha da lista.
type Institution struct {
	ISPB      string  // 8 dígitos
	Code      *string // "001"; nil quando não tem
	ShortName string
	Name      string
	InCompe   bool // participa da compensação de cheques
}

var (
	ispbRe = regexp.MustCompile(`^\d{8}$`)
	codeRe = regexp.MustCompile(`^\d{3}$`)
)

// ErrBadList: o arquivo não tem o formato esperado.
var ErrBadList = errors.New("unexpected format of the financial institutions list")

// ParseList lê o CSV do Banco Central. Aceita UTF-8 (com ou sem BOM) e
// Latin-1, e acha as colunas pelo nome (sem acento, sem maiúsculas), porque o
// arquivo já mudou de codificação e de ordem ao longo dos anos.
func ParseList(r io.Reader) ([]Institution, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 5<<20))
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(raw) {
		if raw, err = charmap.ISO8859_1.NewDecoder().Bytes(raw); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadList, err)
		}
	}

	cr := csv.NewReader(bytes.NewReader(raw))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadList, err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[normalizeHeader(h)] = i
	}
	need := []string{"ispb", "nome_reduzido", "numero_codigo", "nome_extenso"}
	for _, n := range need {
		if _, ok := col[n]; !ok {
			return nil, fmt.Errorf("%w: column %q not found", ErrBadList, n)
		}
	}
	compeCol, hasCompe := col["participa_da_compe"]

	var out []Institution
	seen := map[string]bool{}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadList, err)
		}
		get := func(name string) string {
			if i := col[name]; i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		ispb := get("ispb")
		if !ispbRe.MatchString(ispb) || seen[ispb] {
			continue // linha em branco, rodapé ou repetida
		}
		seen[ispb] = true
		in := Institution{ISPB: ispb, ShortName: get("nome_reduzido"), Name: get("nome_extenso")}
		if in.Name == "" {
			in.Name = in.ShortName
		}
		if in.ShortName == "" {
			in.ShortName = in.Name
		}
		if in.Name == "" {
			continue
		}
		// "n/a" e "0" (as câmaras da B3) não são código de banco.
		if c := get("numero_codigo"); codeRe.MatchString(c) {
			in.Code = &c
		}
		if hasCompe && compeCol < len(rec) {
			in.InCompe = strings.EqualFold(strings.TrimSpace(rec[compeCol]), "sim")
		}
		out = append(out, in)
	}
	if len(out) < MinInstitutions {
		return nil, fmt.Errorf("%w: only %d institutions", ErrBadList, len(out))
	}
	return out, nil
}

// normalizeHeader: "Número_Código" -> "numero_codigo".
func normalizeHeader(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(strings.TrimSpace(s))) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '_' || r == ' ':
			b.WriteRune('_')
		}
	}
	return b.String()
}
