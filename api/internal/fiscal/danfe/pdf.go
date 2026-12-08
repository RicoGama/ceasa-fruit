package danfe

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Options: como imprimir.
type Options struct {
	Copies    int  // vias (cada via começa numa folha nova); 0 = 1
	Cancelled bool // marca d'água "CANCELADA"
}

// Medidas da folha (mm).
const (
	margin    = 5.0
	pageW     = 210.0
	pageH     = 297.0
	contentW  = pageW - 2*margin
	bottom    = pageH - margin
	rowH      = 7.0  // linha de campos (rótulo + valor)
	titleH    = 3.4  // título de seção
	lineH     = 2.6  // linha de texto da tabela de produtos (6 pt)
	headerH   = 33.0 // cabeçalho (emitente, DANFE, chave)
	canhotoH  = 16.0
	extraH    = 28.0 // dados adicionais
	itemsHead = 6.0
)

// Colunas da tabela de produtos (somam 200 mm).
var columns = []struct {
	title string
	w     float64
	align string
}{
	{"CÓDIGO", 13, "L"}, {"DESCRIÇÃO DO PRODUTO / SERVIÇO", 55, "L"}, {"NCM/SH", 13, "C"}, {"O/CST", 9, "C"},
	{"CFOP", 9, "C"}, {"UN", 8, "C"}, {"QUANT.", 15, "R"}, {"VALOR UNIT.", 16, "R"}, {"DESCONTO", 13, "R"},
	{"VALOR TOTAL", 16, "R"}, {"BC ICMS", 13, "R"}, {"V. ICMS", 11, "R"}, {"ALÍQ. ICMS", 9, "R"},
}

type doc struct {
	pdf  *fpdf.Fpdf
	tr   func(string) string
	n    *Note
	opts Options
}

// PDF: o DANFE da NF-e em A4 retrato.
func PDF(n *Note, opts Options) ([]byte, error) {
	if n.Model != 55 {
		return nil, fmt.Errorf("danfe: model %d has no A4 DANFE (NFC-e prints the receipt)", n.Model)
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle(fmt.Sprintf("DANFE NF-e %d", n.Number), true)
	pdf.SetCreator("CEASA Fruit", true)
	d := &doc{pdf: pdf, tr: pdf.UnicodeTranslatorFromDescriptor(""), n: n, opts: opts}

	copies := max(opts.Copies, 1)
	for c := 0; c < copies; c++ {
		d.render()
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// render desenha uma via: folha 1 com tudo; as seguintes com o cabeçalho e
// a continuação dos produtos.
func (d *doc) render() {
	rows := d.itemRows()
	firstTop := d.firstItemsTop()
	firstLimit := bottom - titleH - extraH - 1
	nextTop := margin + headerH + 2*rowH + titleH + itemsHead

	// Quantas folhas: as linhas que cabem na primeira, depois nas seguintes.
	pages, y := 1, firstTop
	limit := firstLimit
	for _, h := range rows {
		if y+h > limit {
			pages++
			y, limit = nextTop, bottom
		}
		y += h
	}

	idx := 0
	for page := 1; page <= pages; page++ {
		d.pdf.AddPage()
		d.watermark()
		var top, lim float64
		if page == 1 {
			y := d.canhoto(margin)
			y = d.header(y, page, pages)
			y = d.recipient(y)
			y = d.bill(y)
			y = d.taxes(y)
			y = d.transport(y)
			top, lim = y, firstLimit
			d.additional(bottom - titleH - extraH)
		} else {
			top, lim = d.header(margin, page, pages), bottom
		}
		y := d.itemsHeader(top)
		start := y
		for idx < len(d.n.Items) && y+rows[idx] <= lim {
			d.itemRow(y, d.n.Items[idx], rows[idx])
			y += rows[idx]
			idx++
		}
		d.itemsGrid(start-itemsHead, lim)
	}
}

// ---------------------------------------------------------------------------
// Desenho
// ---------------------------------------------------------------------------

func (d *doc) font(style string, size float64) { d.pdf.SetFont("Helvetica", style, size) }

// text escreve uma linha (já cortada para caber na largura).
func (d *doc) text(x, y, w, h float64, s, align string) {
	d.pdf.SetXY(x, y)
	d.pdf.CellFormat(w, h, d.fit(s, w), "", 0, align, false, 0, "")
}

// fit corta o texto (já traduzido para a fonte) até caber em w.
func (d *doc) fit(s string, w float64) string {
	t := d.tr(s)
	for len(t) > 0 && d.pdf.GetStringWidth(t) > w-0.6 {
		t = t[:len(t)-1]
	}
	return t
}

// lines quebra o texto em linhas de largura w.
func (d *doc) lines(s string, w float64) []string {
	if strings.TrimSpace(s) == "" {
		return []string{""}
	}
	// Quebra por palavras medindo o texto já na codificação da fonte (o
	// SplitText do fpdf não aceita texto fora do UTF-8).
	limit := w - 1.4
	var out []string
	line := ""
	for _, word := range strings.Fields(d.tr(s)) {
		for d.pdf.GetStringWidth(word) > limit && len(word) > 1 { // palavra maior que a linha
			cut := len(word)
			for cut > 1 && d.pdf.GetStringWidth(word[:cut]) > limit {
				cut--
			}
			if line != "" {
				out, line = append(out, line), ""
			}
			out, word = append(out, word[:cut]), word[cut:]
		}
		switch {
		case line == "":
			line = word
		case d.pdf.GetStringWidth(line+" "+word) <= limit:
			line += " " + word
		default:
			out, line = append(out, line), word
		}
	}
	if line != "" || len(out) == 0 {
		out = append(out, line)
	}
	return out
}

// field: caixa com rótulo pequeno em cima e o valor embaixo.
func (d *doc) field(x, y, w, h float64, label, value, align string) {
	d.pdf.Rect(x, y, w, h, "D")
	d.font("", 5)
	d.text(x+0.3, y+0.3, w-0.6, 2.2, label, "L")
	d.font("", 8)
	d.text(x+0.3, y+h-4.2, w-0.6, 4, value, align)
}

func (d *doc) title(y float64, s string) float64 {
	d.font("B", 6)
	d.text(margin, y+0.2, contentW, titleH-0.4, s, "L")
	return y + titleH
}

func (d *doc) watermark() {
	var mark string
	var r, g, b int
	switch {
	case d.opts.Cancelled:
		mark, r, g, b = "CANCELADA", 200, 0, 0
	case d.n.Environment == 2:
		mark, r, g, b = "SEM VALOR FISCAL", 120, 120, 120
	default:
		return
	}
	d.pdf.SetAlpha(0.18, "Normal")
	d.pdf.SetTextColor(r, g, b)
	d.font("B", 52)
	d.pdf.TransformBegin()
	d.pdf.TransformRotate(45, pageW/2, pageH/2)
	w := d.pdf.GetStringWidth(mark)
	d.pdf.Text(pageW/2-w/2, pageH/2+8, mark)
	d.pdf.TransformEnd()
	d.pdf.SetAlpha(1, "Normal")
	d.pdf.SetTextColor(0, 0, 0)
}

// canhoto: o recibo de entrega, destacável.
func (d *doc) canhoto(y float64) float64 {
	n := d.n
	left := contentW - 40
	dest := ""
	if n.Recipient != nil {
		dest = n.Recipient.Name
	}
	d.pdf.Rect(margin, y, left, 7, "D")
	d.font("", 6)
	txt := fmt.Sprintf("RECEBEMOS DE %s OS PRODUTOS CONSTANTES DA NOTA FISCAL ELETRÔNICA INDICADA AO LADO. EMISSÃO: %s  VALOR TOTAL: R$ %s  DESTINATÁRIO: %s",
		strings.ToUpper(n.Emitter.Name), n.IssuedAt.In(local).Format("02/01/2006"), Number(n.Totals.Total, 2), dest)
	ls := d.lines(txt, left-1)
	for i, l := range ls[:min(len(ls), 2)] {
		d.pdf.SetXY(margin+0.4, y+0.6+float64(i)*2.8)
		d.pdf.CellFormat(left-1, 2.8, l, "", 0, "L", false, 0, "")
	}
	d.field(margin, y+7, 40, canhotoH-7, "DATA DE RECEBIMENTO", "", "L")
	d.field(margin+40, y+7, left-40, canhotoH-7, "IDENTIFICAÇÃO E ASSINATURA DO RECEBEDOR", "", "L")
	x := margin + left
	d.pdf.Rect(x, y, 40, canhotoH, "D")
	d.font("B", 11)
	d.text(x, y+1.5, 40, 5, "NF-e", "C")
	d.font("B", 8)
	d.text(x, y+7, 40, 4, "Nº "+number9(n.Number), "C")
	d.text(x, y+11, 40, 4, fmt.Sprintf("SÉRIE %03d", n.Series), "C")
	// Linha pontilhada para destacar.
	cut := y + canhotoH + 2
	d.pdf.SetDashPattern([]float64{1, 1}, 0)
	d.pdf.Line(margin, cut, margin+contentW, cut)
	d.pdf.SetDashPattern([]float64{}, 0)
	return cut + 2
}

// header: emitente, quadro do DANFE, código de barras e chave, natureza e
// protocolo, inscrições.
func (d *doc) header(y float64, page, pages int) float64 {
	n := d.n
	e := n.Emitter
	// Emitente.
	ew := 80.0
	d.pdf.Rect(margin, y, ew, headerH, "D")
	d.font("", 5)
	d.text(margin+0.3, y+0.3, ew, 2.2, "IDENTIFICAÇÃO DO EMITENTE", "L")
	d.font("B", 9)
	ny := y + 4
	for i, l := range d.lines(e.Name, ew-2) {
		if i == 2 {
			break
		}
		d.pdf.SetXY(margin+1, ny)
		d.pdf.CellFormat(ew-2, 4, l, "", 0, "C", false, 0, "")
		ny += 4
	}
	d.font("", 6.5)
	addr := e.Street + ", " + e.Number
	if e.Complement != "" {
		addr += " - " + e.Complement
	}
	for _, l := range []string{addr, e.District + " - CEP " + CEP(e.CEP), e.City + " - " + e.UF, phone(e.Phone)} {
		if strings.TrimSpace(l) == "" {
			continue
		}
		d.text(margin+1, ny+0.8, ew-2, 3, l, "C")
		ny += 3
	}

	// DANFE.
	x, dw := margin+ew, 34.0
	d.pdf.Rect(x, y, dw, headerH, "D")
	d.font("B", 12)
	d.text(x, y+1.5, dw, 5, "DANFE", "C")
	d.font("", 6)
	d.text(x, y+6.5, dw, 2.6, "DOCUMENTO AUXILIAR DA", "C")
	d.text(x, y+9, dw, 2.6, "NOTA FISCAL ELETRÔNICA", "C")
	d.font("", 6.5)
	d.text(x+2, y+12.5, 20, 3, "0 - ENTRADA", "L")
	d.text(x+2, y+15.5, 20, 3, "1 - SAÍDA", "L")
	d.pdf.Rect(x+dw-9, y+12.8, 6, 5.5, "D")
	d.font("B", 10)
	d.text(x+dw-9, y+13.2, 6, 5, "1", "C")
	d.font("B", 8)
	d.text(x, y+20, dw, 3.5, "Nº "+number9(n.Number), "C")
	d.text(x, y+23.5, dw, 3.5, fmt.Sprintf("SÉRIE %03d", n.Series), "C")
	d.font("", 7)
	d.text(x, y+27.5, dw, 3.5, fmt.Sprintf("FOLHA %d/%d", page, pages), "C")

	// Código de barras e chave.
	x += dw
	kw := contentW - ew - dw
	d.pdf.Rect(x, y, kw, headerH, "D")
	d.barcode(x+3, y+1.5, kw-6, 11)
	d.field(x, y+14, kw, 7.5, "CHAVE DE ACESSO", "", "C")
	d.font("B", 8)
	d.text(x, y+17.2, kw, 4, KeyGroups(n.Key), "C")
	d.font("", 6.5)
	msg := "Consulta de autenticidade no portal nacional da NF-e www.nfe.fazenda.gov.br/portal ou no site da Sefaz Autorizadora"
	if n.EmissionType == 6 {
		msg = "EMITIDA EM CONTINGÊNCIA (SVC-AN). " + msg
	}
	for i, l := range d.lines(msg, kw-2) {
		d.pdf.SetXY(x+1, y+22.5+float64(i)*2.9)
		d.pdf.CellFormat(kw-2, 2.9, l, "", 0, "C", false, 0, "")
	}
	y += headerH

	// Natureza e protocolo.
	prot := n.Protocol
	if n.AuthorizedAt != nil {
		prot += "  " + n.AuthorizedAt.In(local).Format("02/01/2006 15:04:05")
	}
	d.field(margin, y, ew+dw, rowH, "NATUREZA DA OPERAÇÃO", n.Nature, "L")
	d.field(x, y, kw, rowH, "PROTOCOLO DE AUTORIZAÇÃO DE USO", prot, "C")
	y += rowH
	w3 := contentW / 3
	d.field(margin, y, w3, rowH, "INSCRIÇÃO ESTADUAL", e.IE, "L")
	d.field(margin+w3, y, w3, rowH, "INSC. ESTADUAL DO SUBST. TRIBUTÁRIO", "", "L")
	d.field(margin+2*w3, y, w3, rowH, "CNPJ", Document(e.Document), "L")
	return y + rowH
}

// barcode: a chave em Code 128C.
func (d *doc) barcode(x, y, w, h float64) {
	symbols, err := Code128C(d.n.Key)
	if err != nil {
		return
	}
	bars := Bars(symbols)
	modules := 0
	for _, b := range bars {
		modules += b
	}
	unit := w / float64(modules)
	d.pdf.SetFillColor(0, 0, 0)
	for i, b := range bars {
		bw := float64(b) * unit
		if i%2 == 0 {
			d.pdf.Rect(x, y, bw, h, "F")
		}
		x += bw
	}
}

func (d *doc) recipient(y float64) float64 {
	y = d.title(y, "DESTINATÁRIO / REMETENTE")
	r := d.n.Recipient
	if r == nil {
		r = &Party{}
	}
	issued := d.n.IssuedAt.In(local)
	exitDate, exitTime := "", ""
	if t := d.n.ExitAt; t != nil {
		exitDate, exitTime = t.In(local).Format("02/01/2006"), t.In(local).Format("15:04:05")
	}
	addr := strings.TrimSpace(r.Street + ", " + r.Number)
	if r.Street == "" {
		addr = ""
	}
	if r.Complement != "" {
		addr += " - " + r.Complement
	}
	x := margin
	row := func(cells ...struct {
		w            float64
		label, value string
	}) {
		x = margin
		for _, c := range cells {
			d.field(x, y, c.w, rowH, c.label, c.value, "L")
			x += c.w
		}
		y += rowH
	}
	type c = struct {
		w            float64
		label, value string
	}
	row(c{125, "NOME / RAZÃO SOCIAL", r.Name}, c{45, "CNPJ / CPF", Document(r.Document)}, c{30, "DATA DA EMISSÃO", issued.Format("02/01/2006")})
	row(c{95, "ENDEREÇO", addr}, c{45, "BAIRRO / DISTRITO", r.District}, c{30, "CEP", CEP(r.CEP)}, c{30, "DATA DA SAÍDA", exitDate})
	row(c{70, "MUNICÍPIO", r.City}, c{35, "FONE / FAX", phone(r.Phone)}, c{10, "UF", r.UF}, c{55, "INSCRIÇÃO ESTADUAL", r.IE},
		c{30, "HORA DA SAÍDA", exitTime})
	return y
}

// bill: duplicatas (venda a prazo) ou a forma de pagamento.
func (d *doc) bill(y float64) float64 {
	b := d.n.Bill
	if b == nil || len(b.Duplicates) == 0 {
		if len(d.n.Payments) == 0 {
			return y
		}
		y = d.title(y, "PAGAMENTO")
		var parts []string
		for _, p := range d.n.Payments {
			parts = append(parts, PaymentName(p.Kind, p.Desc)+": R$ "+Number(p.Amount, 2))
		}
		d.pdf.Rect(margin, y, contentW, 5, "D")
		d.font("", 7)
		d.text(margin+0.5, y+0.6, contentW-1, 4, strings.Join(parts, "   "), "L")
		return y + 5
	}
	y = d.title(y, "FATURA / DUPLICATAS")
	const perRow, w, h = 5, contentW / 5, 9.0
	for i, dup := range b.Duplicates {
		x := margin + float64(i%perRow)*w
		yy := y + float64(i/perRow)*h
		d.pdf.Rect(x, yy, w, h, "D")
		d.font("", 6.5)
		d.text(x+1, yy+0.5, w-2, 2.7, "Num.: "+dup.Number, "L")
		d.text(x+1, yy+3.2, w-2, 2.7, "Venc.: "+dup.Due.Format("02/01/2006"), "L")
		d.font("B", 6.5)
		d.text(x+1, yy+5.9, w-2, 2.7, "Valor: R$ "+Number(dup.Amount, 2), "L")
	}
	rows := (len(b.Duplicates) + perRow - 1) / perRow
	return y + float64(rows)*h
}

func (d *doc) taxes(y float64) float64 {
	y = d.title(y, "CÁLCULO DO IMPOSTO")
	t := d.n.Totals
	w := contentW / 8
	values := [][2]string{
		{"BASE DE CÁLC. DO ICMS", t.ICMSBase}, {"VALOR DO ICMS", t.ICMS}, {"BASE DE CÁLC. ICMS S.T.", t.STBase},
		{"VALOR DO ICMS SUBST.", t.ST}, {"V. IMP. IMPORTAÇÃO", t.Import}, {"VALOR DO PIS", t.PIS},
		{"VALOR DA COFINS", t.COFINS}, {"V. TOTAL PRODUTOS", t.Products},
		{"VALOR DO FRETE", t.Freight}, {"VALOR DO SEGURO", t.Insurance}, {"DESCONTO", t.Discount},
		{"OUTRAS DESPESAS", t.Other}, {"VALOR TOTAL IPI", t.IPI}, {"V. APROX. TRIBUTOS", t.Taxes}, {"", ""},
		{"V. TOTAL DA NOTA", t.Total},
	}
	for i, v := range values {
		x := margin + float64(i%8)*w
		yy := y + float64(i/8)*rowH
		value := ""
		if v[0] != "" {
			value = Number(v[1], 2)
		}
		if i == len(values)-1 {
			d.pdf.SetFillColor(235, 235, 235)
			d.pdf.Rect(x, yy, w, rowH, "F")
		}
		d.field(x, yy, w, rowH, v[0], value, "R")
	}
	return y + 2*rowH
}

func (d *doc) transport(y float64) float64 {
	y = d.title(y, "TRANSPORTADOR / VOLUMES TRANSPORTADOS")
	freight := map[int]string{
		0: "0-Por conta do Remetente", 1: "1-Por conta do Destinatário", 2: "2-Por conta de Terceiros",
		3: "3-Próprio por conta do Rem.", 4: "4-Próprio por conta do Dest.", 9: "9-Sem Ocorrência de Transporte",
	}[d.n.Freight]
	name := ""
	if d.n.Freight == 3 {
		name = d.n.Emitter.Name
	}
	x := margin
	for _, c := range []struct {
		w            float64
		label, value string
	}{{75, "NOME / RAZÃO SOCIAL", name}, {45, "FRETE POR CONTA", freight}, {20, "CÓDIGO ANTT", ""}, {20, "PLACA DO VEÍCULO", ""},
		{10, "UF", ""}, {30, "CNPJ / CPF", ""}} {
		d.field(x, y, c.w, rowH, c.label, c.value, "L")
		x += c.w
	}
	return y + rowH
}

// firstItemsTop: onde começam as linhas de produto na primeira folha.
func (d *doc) firstItemsTop() float64 {
	y := margin + canhotoH + 4 + headerH + 2*rowH // canhoto, cabeçalho, natureza, inscrições
	y += titleH + 3*rowH                          // destinatário
	if b := d.n.Bill; b != nil && len(b.Duplicates) > 0 {
		y += titleH + float64((len(b.Duplicates)+4)/5)*9
	} else if len(d.n.Payments) > 0 {
		y += titleH + 5
	}
	y += titleH + 2*rowH // imposto
	y += titleH + rowH   // transporte
	return y + titleH + itemsHead
}

// itemRows: a altura de cada linha de produto (a descrição quebra).
func (d *doc) itemRows() []float64 {
	d.font("", 6)
	out := make([]float64, len(d.n.Items))
	for i, it := range d.n.Items {
		out[i] = float64(len(d.lines(it.Description, columns[1].w)))*lineH + 1.2
	}
	return out
}

func (d *doc) itemsHeader(y float64) float64 {
	y = d.title(y, "DADOS DOS PRODUTOS / SERVIÇOS")
	x := margin
	d.pdf.SetFillColor(235, 235, 235)
	d.pdf.Rect(margin, y, contentW, itemsHead, "FD")
	d.font("B", 5)
	for _, c := range columns {
		ls := d.lines(c.title, c.w)
		top := y + (itemsHead-float64(len(ls))*2.2)/2
		for i, l := range ls {
			d.pdf.SetXY(x, top+float64(i)*2.2)
			d.pdf.CellFormat(c.w, 2.2, l, "", 0, "C", false, 0, "")
		}
		x += c.w
	}
	return y + itemsHead
}

func (d *doc) itemRow(y float64, it Item, h float64) {
	values := []string{
		it.Code, it.Description, it.NCM, it.Origin + it.CST, it.CFOP, it.Unit, Quantity(it.Quantity), price(it.UnitPrice),
		Number(it.Discount, 2), Number(it.Total, 2), Number(it.ICMSBase, 2), Number(it.ICMSValue, 2), Number(it.ICMSRate, 2),
	}
	d.font("", 6)
	x := margin
	for i, c := range columns {
		if i == 1 {
			for j, l := range d.lines(values[i], c.w) {
				d.pdf.SetXY(x+0.4, y+0.6+float64(j)*lineH)
				d.pdf.CellFormat(c.w-0.8, lineH, l, "", 0, "L", false, 0, "")
			}
		} else {
			d.text(x+0.3, y+0.6, c.w-0.6, lineH, values[i], c.align)
		}
		x += c.w
	}
	// Separador leve entre os itens.
	d.pdf.SetDrawColor(210, 210, 210)
	d.pdf.Line(margin, y+h, margin+contentW, y+h)
	d.pdf.SetDrawColor(0, 0, 0)
}

// itemsGrid: a moldura e as linhas verticais da tabela até o fim da área.
func (d *doc) itemsGrid(top, lim float64) {
	d.pdf.Rect(margin, top, contentW, lim-top, "D")
	x := margin
	for _, c := range columns[:len(columns)-1] {
		x += c.w
		d.pdf.Line(x, top, x, lim)
	}
}

// additional: dados adicionais (informações complementares e reservado ao fisco).
func (d *doc) additional(y float64) {
	y = d.title(y, "DADOS ADICIONAIS")
	n := d.n
	var info []string
	if n.Environment == 2 {
		info = append(info, "EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO - SEM VALOR FISCAL.")
	}
	if n.EmissionType != 1 && n.ContingencyAt != nil {
		info = append(info, fmt.Sprintf("DANFE em contingência (%s). Entrada em contingência: %s. Justificativa: %s.",
			map[int]string{6: "SVC-AN", 9: "offline"}[n.EmissionType], n.ContingencyAt.In(local).Format("02/01/2006 15:04:05"),
			n.ContingencyReason))
	}
	if n.AdditionalInfo != "" {
		info = append(info, n.AdditionalInfo)
	}
	if n.Recipient != nil && n.Recipient.Email != "" {
		info = append(info, "E-mail do destinatário: "+n.Recipient.Email)
	}
	iw := 140.0
	d.pdf.Rect(margin, y, iw, extraH, "D")
	d.pdf.Rect(margin+iw, y, contentW-iw, extraH, "D")
	d.font("", 5)
	d.text(margin+0.3, y+0.3, iw, 2.2, "INFORMAÇÕES COMPLEMENTARES", "L")
	d.text(margin+iw+0.3, y+0.3, contentW-iw, 2.2, "RESERVADO AO FISCO", "L")
	d.font("", 6.5)
	max := int(math.Floor((extraH - 3) / 2.8))
	ls := d.lines(strings.Join(info, " "), iw-1)
	for i, l := range ls {
		if i == max {
			break
		}
		d.pdf.SetXY(margin+0.5, y+2.8+float64(i)*2.8)
		d.pdf.CellFormat(iw-1, 2.8, l, "", 0, "L", false, 0, "")
	}
	if n.FiscoInfo != "" {
		for i, l := range d.lines(n.FiscoInfo, contentW-iw-1) {
			if i == max {
				break
			}
			d.pdf.SetXY(margin+iw+0.5, y+2.8+float64(i)*2.8)
			d.pdf.CellFormat(contentW-iw-1, 2.8, l, "", 0, "L", false, 0, "")
		}
	}
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

// number9: 000.001.234.
func number9(n int) string {
	s := fmt.Sprintf("%09d", n)
	return s[:3] + "." + s[3:6] + "." + s[6:]
}

// price: valor unitário com 2 a 4 casas.
func price(s string) string {
	out := Number(s, 4)
	for strings.HasSuffix(out, "0") && len(out)-strings.Index(out, ",") > 3 {
		out = out[:len(out)-1]
	}
	return out
}

func phone(p string) string {
	switch len(p) {
	case 10:
		return "(" + p[:2] + ") " + p[2:6] + "-" + p[6:]
	case 11:
		return "(" + p[:2] + ") " + p[2:7] + "-" + p[7:]
	}
	return p
}
