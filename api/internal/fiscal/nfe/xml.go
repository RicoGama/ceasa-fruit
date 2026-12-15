package nfe

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	nsNFe   = "http://www.portalfiscal.inf.br/nfe"
	version = "4.00"
)

// ErrUnsupportedTax: CST que a nota ainda não sabe montar (ex.: ICMS com
// substituição tributária). O pacote fiscal mostra como pendência.
var ErrUnsupportedTax = errors.New("unsupported tax situation")

// SupportedICMS diz se o CST/CSOSN do ICMS já é montado.
func SupportedICMS(cst string) bool {
	switch cst {
	case "00", "40", "41", "50", "90", "102", "103", "300", "400", "900":
		return true
	}
	return false
}

// SupportedPISCOFINS diz se o CST de PIS/COFINS já é montado (03, por
// quantidade, não).
func SupportedPISCOFINS(cst string) bool {
	n, err := strconv.Atoi(cst)
	return err == nil && len(cst) == 2 && ((n >= 1 && n <= 2) || (n >= 4 && n <= 9) || (n >= 49 && n <= 99))
}

// writer monta o XML já na forma canônica: sem espaços entre os elementos,
// sem elemento vazio, texto escapado como o C14N escapa.
type writer struct{ b strings.Builder }

// write junta os pedaços direto no buffer (sem criar strings intermediárias).
func (w *writer) write(parts ...string) {
	for _, p := range parts {
		w.b.WriteString(p)
	}
}

func (w *writer) open(name string)  { w.write("<", name, ">") }
func (w *writer) close(name string) { w.write("</", name, ">") }

// leaf escreve um campo obrigatório.
func (w *writer) leaf(name, v string) {
	w.write("<", name, ">", escaper.Replace(v), "</", name, ">")
}

// opt escreve o campo só se tiver valor (o leiaute não aceita elemento vazio).
func (w *writer) opt(name, v string) {
	if v != "" {
		w.leaf(name, v)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// buildInfNFe devolve o <infNFe> e a chave de acesso.
func buildInfNFe(d *Document) (string, string, error) {
	if err := check(d); err != nil {
		return "", "", err
	}
	key := d.Key().String()
	homolog := d.Environment == Homologation
	w := &writer{}
	w.write(`<infNFe Id="NFe`, key, `" versao="`, version, `">`)

	// --- Identificação ---------------------------------------------------------------
	w.open("ide")
	w.leaf("cUF", itoa(d.Emitter.UFCode))
	w.leaf("cNF", d.Code)
	w.leaf("natOp", clean(d.OperationNature, 60))
	w.leaf("mod", itoa(d.Model))
	w.leaf("serie", itoa(d.Series))
	w.leaf("nNF", itoa(d.Number))
	w.leaf("dhEmi", dateTime(d.IssuedAt))
	if d.Model == ModelNFe {
		w.leaf("dhSaiEnt", dateTime(d.IssuedAt))
	}
	w.leaf("tpNF", "1") // saída
	dest := "1"
	if d.Interstate {
		dest = "2"
	}
	w.leaf("idDest", dest)
	w.leaf("cMunFG", itoa(d.Emitter.Address.CityCode))
	if d.Model == ModelNFCe {
		w.leaf("tpImp", "4") // DANFE NFC-e
	} else {
		w.leaf("tpImp", "1") // retrato
	}
	w.leaf("tpEmis", itoa(d.emissionType()))
	w.leaf("cDV", key[43:])
	w.leaf("tpAmb", itoa(d.Environment))
	w.leaf("finNFe", "1") // normal
	if d.FinalConsumer {
		w.leaf("indFinal", "1")
	} else {
		w.leaf("indFinal", "0")
	}
	w.leaf("indPres", itoa(d.Presence))
	if d.Presence != 1 && d.Presence != 0 && d.Presence != 5 {
		w.leaf("indIntermed", "0") // venda própria, sem plataforma de terceiros
	}
	w.leaf("procEmi", "0")
	w.leaf("verProc", clean(d.Software, 20))
	if d.emissionType() != EmissionNormal {
		w.leaf("dhCont", dateTime(d.ContingencyAt))
		w.leaf("xJust", clean(d.ContingencyReason, 256))
	}
	w.close("ide")

	// --- Emitente --------------------------------------------------------------------
	e := d.Emitter
	w.open("emit")
	w.leaf("CNPJ", e.CNPJ)
	w.leaf("xNome", clean(e.Name, 60))
	w.opt("xFant", clean(e.TradeName, 60))
	w.open("enderEmit")
	address(w, e.Address, true)
	w.close("enderEmit")
	w.leaf("IE", e.IE)
	w.leaf("CRT", itoa(e.CRT))
	w.close("emit")

	// --- Destinatário ----------------------------------------------------------------
	if r := d.Recipient; r != nil {
		w.open("dest")
		if len(r.Document) == 14 {
			w.leaf("CNPJ", r.Document)
		} else {
			w.leaf("CPF", r.Document)
		}
		name := clean(r.Name, 60)
		if homolog {
			name = homologationName
		}
		w.leaf("xNome", name)
		if r.Address != nil {
			w.open("enderDest")
			address(w, *r.Address, false)
			w.close("enderDest")
		}
		w.leaf("indIEDest", itoa(r.IndIE))
		if r.IndIE == 1 {
			w.leaf("IE", r.IE)
		}
		w.opt("email", clean(r.Email, 60))
		w.close("dest")
	}

	// --- Itens -----------------------------------------------------------------------
	for i, it := range d.Items {
		w.write(`<det nItem="`, itoa(i+1), `">`)
		w.open("prod")
		w.leaf("cProd", clean(it.Code, 60))
		w.leaf("cEAN", "SEM GTIN")
		desc := clean(it.Description, 120)
		if homolog && d.Model == ModelNFCe && i == 0 {
			desc = homologationItem
		}
		w.leaf("xProd", desc)
		w.leaf("NCM", it.NCM)
		w.opt("CEST", it.CEST)
		w.leaf("CFOP", it.CFOP)
		unit := clean(it.Unit, 6)
		w.leaf("uCom", unit)
		w.leaf("qCom", qty(it.Quantity))
		w.leaf("vUnCom", unitPrice(it.UnitPrice))
		w.leaf("vProd", dec2(it.Gross))
		w.leaf("cEANTrib", "SEM GTIN")
		w.leaf("uTrib", unit)
		w.leaf("qTrib", qty(it.Quantity))
		w.leaf("vUnTrib", unitPrice(it.UnitPrice))
		if it.Freight.IsPositive() {
			w.leaf("vFrete", dec2(it.Freight))
		}
		if it.Discount.IsPositive() {
			w.leaf("vDesc", dec2(it.Discount))
		}
		w.leaf("indTot", "1")
		w.close("prod")

		w.open("imposto")
		if err := icms(w, it); err != nil {
			return "", "", fmt.Errorf("item %d: %w", i+1, err)
		}
		if err := pisCofins(w, "PIS", it.PIS); err != nil {
			return "", "", fmt.Errorf("item %d: %w", i+1, err)
		}
		if err := pisCofins(w, "COFINS", it.COFINS); err != nil {
			return "", "", fmt.Errorf("item %d: %w", i+1, err)
		}
		w.close("imposto")
		w.close("det")
	}

	// --- Totais ----------------------------------------------------------------------
	t := d.Totals()
	zero := "0.00"
	w.open("total")
	w.open("ICMSTot")
	w.leaf("vBC", dec2(t.ICMSBase))
	w.leaf("vICMS", dec2(t.ICMS))
	w.leaf("vICMSDeson", zero)
	w.leaf("vFCP", zero)
	w.leaf("vBCST", zero)
	w.leaf("vST", zero)
	w.leaf("vFCPST", zero)
	w.leaf("vFCPSTRet", zero)
	w.leaf("vProd", dec2(t.Products))
	w.leaf("vFrete", dec2(t.Freight))
	w.leaf("vSeg", zero)
	w.leaf("vDesc", dec2(t.Discount))
	w.leaf("vII", zero)
	w.leaf("vIPI", zero)
	w.leaf("vIPIDevol", zero)
	w.leaf("vPIS", dec2(t.PIS))
	w.leaf("vCOFINS", dec2(t.COFINS))
	w.leaf("vOutro", zero)
	w.leaf("vNF", dec2(t.Total))
	w.close("ICMSTot")
	w.close("total")

	// --- Transporte, cobrança, pagamento ---------------------------------------------
	w.open("transp")
	w.leaf("modFrete", itoa(d.Freight))
	w.close("transp")

	if b := d.Bill; b != nil && d.Model == ModelNFe {
		w.open("cobr")
		w.open("fat")
		w.leaf("nFat", clean(b.Number, 60))
		w.leaf("vOrig", dec2(b.Original))
		w.leaf("vDesc", dec2(b.Discount))
		w.leaf("vLiq", dec2(b.Net))
		w.close("fat")
		for _, dup := range b.Duplicates {
			w.open("dup")
			w.leaf("nDup", dup.Number)
			w.leaf("dVenc", dup.Due.Format("2006-01-02"))
			w.leaf("vDup", dec2(dup.Amount))
			w.close("dup")
		}
		w.close("cobr")
	}

	w.open("pag")
	for _, p := range d.Payments {
		w.open("detPag")
		if p.Deferred {
			w.leaf("indPag", "1")
		} else {
			w.leaf("indPag", "0")
		}
		w.leaf("tPag", p.Kind)
		if p.Kind == "99" {
			w.leaf("xPag", clean(p.Desc, 60))
		}
		w.leaf("vPag", dec2(p.Amount))
		w.close("detPag")
	}
	w.close("pag")

	// --- Informações adicionais e responsável técnico --------------------------------
	if info := clean(d.AdditionalInfo, 5000); info != "" {
		w.open("infAdic")
		w.leaf("infCpl", info)
		w.close("infAdic")
	}
	if rt := d.Tech; rt != nil {
		w.open("infRespTec")
		w.leaf("CNPJ", rt.CNPJ)
		w.leaf("xContato", clean(rt.Contact, 60))
		w.leaf("email", clean(rt.Email, 60))
		w.leaf("fone", rt.Phone)
		w.close("infRespTec")
	}
	w.b.WriteString("</infNFe>")
	return w.b.String(), key, nil
}

func address(w *writer, a Address, emitter bool) {
	w.leaf("xLgr", clean(a.Street, 60))
	w.leaf("nro", clean(a.Number, 60))
	w.opt("xCpl", clean(a.Complement, 60))
	w.leaf("xBairro", clean(a.District, 60))
	w.leaf("cMun", itoa(a.CityCode))
	w.leaf("xMun", clean(a.CityName, 60))
	w.leaf("UF", a.UF)
	if emitter || a.CEP != "" {
		w.leaf("CEP", a.CEP)
	}
	w.leaf("cPais", "1058")
	w.leaf("xPais", "BRASIL")
	if p := digits(a.Phone); len(p) >= 6 && len(p) <= 14 {
		w.leaf("fone", p)
	}
}

// icms monta o grupo do ICMS do item pelo CST (regime normal) ou CSOSN
// (Simples Nacional).
func icms(w *writer, it Item) error {
	orig, t := itoa(it.Origin), it.ICMS
	withRate := t.Rate > 0
	w.open("ICMS")
	switch t.CST {
	case "00":
		w.open("ICMS00")
		w.leaf("orig", orig)
		w.leaf("CST", t.CST)
		w.leaf("modBC", "3") // valor da operação
		w.leaf("vBC", dec2(t.Base))
		w.leaf("pICMS", rate(t.Rate))
		w.leaf("vICMS", dec2(t.Value))
		w.close("ICMS00")
	case "40", "41", "50":
		w.open("ICMS40")
		w.leaf("orig", orig)
		w.leaf("CST", t.CST)
		w.close("ICMS40")
	case "90":
		w.open("ICMS90")
		w.leaf("orig", orig)
		w.leaf("CST", t.CST)
		if withRate {
			w.leaf("modBC", "3")
			w.leaf("vBC", dec2(t.Base))
			w.leaf("pICMS", rate(t.Rate))
			w.leaf("vICMS", dec2(t.Value))
		}
		w.close("ICMS90")
	case "102", "103", "300", "400":
		w.open("ICMSSN102")
		w.leaf("orig", orig)
		w.leaf("CSOSN", t.CST)
		w.close("ICMSSN102")
	case "900":
		w.open("ICMSSN900")
		w.leaf("orig", orig)
		w.leaf("CSOSN", t.CST)
		if withRate {
			w.leaf("modBC", "3")
			w.leaf("vBC", dec2(t.Base))
			w.leaf("pICMS", rate(t.Rate))
			w.leaf("vICMS", dec2(t.Value))
		}
		w.close("ICMSSN900")
	default:
		return fmt.Errorf("ICMS CST %s: %w", t.CST, ErrUnsupportedTax)
	}
	w.close("ICMS")
	return nil
}

// pisCofins monta o grupo do PIS ou da COFINS.
func pisCofins(w *writer, tax string, t Tax) error {
	if !SupportedPISCOFINS(t.CST) {
		return fmt.Errorf("%s CST %s: %w", tax, t.CST, ErrUnsupportedTax)
	}
	n, _ := strconv.Atoi(t.CST)
	w.open(tax)
	switch {
	case n <= 2:
		w.open(tax + "Aliq")
		w.leaf("CST", t.CST)
		w.leaf("vBC", dec2(t.Base))
		w.leaf("p"+tax, rate(t.Rate))
		w.leaf("v"+tax, dec2(t.Value))
		w.close(tax + "Aliq")
	case n <= 9:
		w.open(tax + "NT")
		w.leaf("CST", t.CST)
		w.close(tax + "NT")
	default:
		w.open(tax + "Outr")
		w.leaf("CST", t.CST)
		w.leaf("vBC", dec2(t.Base))
		w.leaf("p"+tax, rate(t.Rate))
		w.leaf("v"+tax, dec2(t.Value))
		w.close(tax + "Outr")
	}
	w.close(tax)
	return nil
}

// check confere o mínimo para o XML sair válido.
func check(d *Document) error {
	switch {
	case d.Model != ModelNFe && d.Model != ModelNFCe:
		return errors.New("invalid model")
	case d.Number < 1 || d.Number > 999_999_999:
		return errors.New("invalid number")
	case len(d.Code) != 8 || digits(d.Code) != d.Code:
		return errors.New("cNF must have 8 digits")
	case len(d.Emitter.CNPJ) != 14 || d.Emitter.IE == "" || d.Emitter.UFCode == 0:
		return errors.New("incomplete emitter")
	case len(d.Items) == 0 || len(d.Items) > 990:
		return errors.New("the invoice needs 1 to 990 items")
	case d.Model == ModelNFe && d.Recipient == nil:
		return errors.New("NF-e needs a recipient")
	case d.Model == ModelNFCe && d.CSC == nil:
		return errors.New("NFC-e needs the CSC")
	case d.Model == ModelNFe && d.emissionType() != EmissionNormal && d.emissionType() != EmissionSVCAN,
		d.Model == ModelNFCe && d.emissionType() != EmissionNormal && d.emissionType() != EmissionOffline:
		return errors.New("invalid emission type for the model")
	case d.emissionType() != EmissionNormal && (d.ContingencyAt.IsZero() || len([]rune(d.ContingencyReason)) < 15):
		return errors.New("contingency needs the time and a reason with at least 15 characters")
	}
	var paid int64
	for _, p := range d.Payments {
		paid += p.Amount.Cents()
	}
	if t := d.Totals().Total; len(d.Payments) == 0 || paid != t.Cents() {
		return fmt.Errorf("payments add up to %d cents, the invoice to %d", paid, t.Cents())
	}
	return nil
}
