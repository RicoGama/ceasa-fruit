package legacy

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"math"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Os relatórios do sistema antigo (Delphi + QuickReport) usam fonte de
// largura fixa, mas o `pdftotext -layout` refaz os espaços de um jeito que
// muda de página para página. Aqui as linhas são remontadas pela posição de
// cada palavra (pdftotext -bbox): coluna = (x − margem) ÷ largura do
// caractere. Assim cada campo cai sempre na mesma coluna.

var (
	pageRe = regexp.MustCompile(`(?s)<page [^>]*>(.*?)</page>`)
	wordRe = regexp.MustCompile(`<word xMin="([\d.]+)" yMin="([\d.]+)" xMax="([\d.]+)" yMax="[\d.]+">(.*?)</word>`)
)

type word struct {
	x, y, x2 float64
	text     string
}

// PDFLines extrai o PDF e devolve as linhas em colunas fixas.
func PDFLines(path string) ([]string, error) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil, errors.New("para ler PDF, instale o pdftotext: sudo apt install poppler-utils")
	}
	var out, stderr bytes.Buffer
	cmd := exec.Command(bin, "-bbox", "-enc", "UTF-8", path, "-")
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("lendo %s: %v %s", path, err, stderr.String())
	}
	return BBoxLines(out.String()), nil
}

// BBoxLines remonta as linhas a partir da saída do `pdftotext -bbox`.
func BBoxLines(doc string) []string {
	pages := pageRe.FindAllStringSubmatch(doc, -1)
	var all [][]word
	var widths []float64
	for _, pg := range pages {
		var ws []word
		for _, m := range wordRe.FindAllStringSubmatch(pg[1], -1) {
			x, _ := strconv.ParseFloat(m[1], 64)
			y, _ := strconv.ParseFloat(m[2], 64)
			x2, _ := strconv.ParseFloat(m[3], 64)
			t := html.UnescapeString(m[4])
			ws = append(ws, word{x, y, x2, t})
			if n := len([]rune(t)); n >= 4 {
				widths = append(widths, (x2-x)/float64(n))
			}
		}
		all = append(all, ws)
	}
	pitch := median(widths)
	if pitch <= 0 {
		pitch = 6
	}
	var lines []string
	for _, ws := range all {
		if len(ws) == 0 {
			continue
		}
		margin := math.MaxFloat64
		for _, w := range ws {
			margin = math.Min(margin, w.x)
		}
		byY := map[int][]word{}
		var ys []int
		for _, w := range ws {
			y := int(math.Round(w.y))
			if _, ok := byY[y]; !ok {
				ys = append(ys, y)
			}
			byY[y] = append(byY[y], w)
		}
		sort.Ints(ys)
		for _, y := range ys {
			row := byY[y]
			sort.Slice(row, func(i, j int) bool { return row[i].x < row[j].x })
			var b strings.Builder
			n := 0
			for _, w := range row {
				col := int(math.Round((w.x - margin) / pitch))
				switch {
				case col > n:
					b.WriteString(strings.Repeat(" ", col-n))
					n = col
				case n > 0:
					b.WriteByte(' ')
					n++
				}
				b.WriteString(w.text)
				n += len([]rune(w.text))
			}
			lines = append(lines, b.String())
		}
	}
	return lines
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[len(s)/2]
}

// cut devolve as colunas [from, to) da linha (em caracteres), sem espaços nas pontas.
func cut(line string, from, to int) string {
	r := []rune(line)
	if from >= len(r) {
		return ""
	}
	if to > len(r) || to < 0 {
		to = len(r)
	}
	return strings.TrimSpace(string(r[from:to]))
}
