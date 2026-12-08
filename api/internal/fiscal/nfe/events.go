package nfe

import (
	"crypto"
	"crypto/x509"
	"errors"
	"fmt"
	"time"
)

// Mensagens para a SEFAZ (etapa 5c): as consultas sem assinatura e os
// eventos e a inutilização, assinados como a nota. Tudo sai já na forma
// canônica, como o <NFe>.

// Tipos de evento.
const (
	EventCancel     = "110111"
	EventCorrection = "110110"
)

const eventVersion = "1.00"

// CorrectionConditions: o texto fixo da carta de correção (xCondUso), como
// o leiaute exige, sem acentos.
const CorrectionConditions = "A Carta de Correcao e disciplinada pelo paragrafo 1o-A do art. 7o do Convenio S/N, de 15 de dezembro de 1970 " +
	"e pode ser utilizada para regularizacao de erro ocorrido na emissao de documento fiscal, desde que o erro nao esteja relacionado com: " +
	"I - as variaveis que determinam o valor do imposto tais como: base de calculo, aliquota, diferenca de preco, quantidade, valor da " +
	"operacao ou da prestacao; II - a correcao de dados cadastrais que implique mudanca do remetente ou do destinatario; III - a data de " +
	"emissao ou de saida."

// Event: um evento da nota autorizada.
type Event struct {
	Type        string // EventCancel ou EventCorrection
	UFCode      int    // cOrgao: o código IBGE da UF do emitente
	Environment int
	CNPJ        string
	Key         string // chave de acesso da nota
	Seq         int    // nSeqEvento (cancelamento: 1; carta de correção: 1 a 20)
	At          time.Time
	Protocol    string // cancelamento: o protocolo de autorização da nota
	Text        string // cancelamento: a justificativa; carta: a correção
}

// SignedEvent: o evento pronto.
type SignedEvent struct {
	ID       string // Id do infEvento
	Envelope []byte // <envEvento> para transmitir
	Evento   string // o <evento> assinado (vai no procEventoNFe)
}

// SignEvent monta e assina o evento (idLote: número do lote, até 15 dígitos).
func SignEvent(e Event, lot int64, signer crypto.Signer, cert *x509.Certificate) (*SignedEvent, error) {
	if len(e.Key) != 44 {
		return nil, errors.New("invalid access key")
	}
	text := clean(e.Text, 1000)
	var desc string
	switch e.Type {
	case EventCancel:
		desc = "Cancelamento"
		text = clean(e.Text, 255)
		if e.Protocol == "" {
			return nil, errors.New("the cancellation needs the authorization protocol")
		}
	case EventCorrection:
		desc = "Carta de Correcao"
	default:
		return nil, fmt.Errorf("unknown event type %q", e.Type)
	}
	if len([]rune(text)) < 15 {
		return nil, errors.New("the text must have at least 15 characters")
	}
	if e.Seq < 1 || e.Seq > 20 {
		return nil, errors.New("event sequence out of range")
	}
	id := fmt.Sprintf("ID%s%s%02d", e.Type, e.Key, e.Seq)
	w := &writer{}
	w.write(`<infEvento Id="`, id, `">`)
	w.leaf("cOrgao", itoa(e.UFCode))
	w.leaf("tpAmb", itoa(e.Environment))
	w.leaf("CNPJ", digits(e.CNPJ))
	w.leaf("chNFe", e.Key)
	w.leaf("dhEvento", dateTime(e.At))
	w.leaf("tpEvento", e.Type)
	w.leaf("nSeqEvento", itoa(e.Seq))
	w.leaf("verEvento", eventVersion)
	w.write(`<detEvento versao="`, eventVersion, `">`)
	w.leaf("descEvento", desc)
	if e.Type == EventCancel {
		w.leaf("nProt", e.Protocol)
		w.leaf("xJust", text)
	} else {
		w.leaf("xCorrecao", text)
		w.leaf("xCondUso", CorrectionConditions)
	}
	w.write("</detEvento></infEvento>")
	inf := w.b.String()
	sig, err := signElement(inf, "infEvento", id, signer, cert)
	if err != nil {
		return nil, err
	}
	evento := `<evento versao="` + eventVersion + `">` + inf + sig + `</evento>`
	env := `<envEvento xmlns="` + nsNFe + `" versao="` + eventVersion + `"><idLote>` + itoa(int(lot%1e15)) + `</idLote>` + evento + `</envEvento>`
	return &SignedEvent{ID: id, Envelope: []byte(env), Evento: evento}, nil
}

// EventProc: o evento registrado, para guardar (procEventoNFe).
func EventProc(evento, retEvento string) string {
	return `<procEventoNFe xmlns="` + nsNFe + `" versao="` + eventVersion + `">` + evento + retEvento + `</procEventoNFe>`
}

// Inutilization: um intervalo de números que não vai ser usado.
type Inutilization struct {
	UFCode      int
	Environment int
	CNPJ        string
	Model       int
	Series      int
	First, Last int
	Year        int // ano da inutilização (2 dígitos saem dele)
	Reason      string
}

// SignedInutilization: o pedido pronto.
type SignedInutilization struct {
	ID       string
	Envelope []byte // <inutNFe> assinado
}

// SignInutilization monta e assina o pedido de inutilização.
func SignInutilization(in Inutilization, signer crypto.Signer, cert *x509.Certificate) (*SignedInutilization, error) {
	reason := clean(in.Reason, 255)
	switch {
	case len([]rune(reason)) < 15:
		return nil, errors.New("the reason must have at least 15 characters")
	case in.First < 1 || in.Last < in.First || in.Last > 999999999:
		return nil, errors.New("invalid number range")
	case in.Model != ModelNFe && in.Model != ModelNFCe:
		return nil, errors.New("invalid model")
	}
	cnpj := digits(in.CNPJ)
	yy := fmt.Sprintf("%02d", in.Year%100)
	id := fmt.Sprintf("ID%02d%s%s%02d%03d%09d%09d", in.UFCode, yy, cnpj, in.Model, in.Series, in.First, in.Last)
	w := &writer{}
	w.write(`<infInut Id="`, id, `">`)
	w.leaf("tpAmb", itoa(in.Environment))
	w.leaf("xServ", "INUTILIZAR")
	w.leaf("cUF", itoa(in.UFCode))
	w.leaf("ano", yy)
	w.leaf("CNPJ", cnpj)
	w.leaf("mod", itoa(in.Model))
	w.leaf("serie", itoa(in.Series))
	w.leaf("nNFIni", itoa(in.First))
	w.leaf("nNFFin", itoa(in.Last))
	w.leaf("xJust", reason)
	w.write("</infInut>")
	inf := w.b.String()
	sig, err := signElement(inf, "infInut", id, signer, cert)
	if err != nil {
		return nil, err
	}
	return &SignedInutilization{ID: id, Envelope: []byte(`<inutNFe xmlns="` + nsNFe + `" versao="` + version + `">` + inf + sig + `</inutNFe>`)}, nil
}

// InutilizationProc: a inutilização registrada, para guardar (procInutNFe).
func InutilizationProc(inutNFe, retInutNFe string) string {
	return `<procInutNFe xmlns="` + nsNFe + `" versao="` + version + `">` + stripNS(inutNFe) + retInutNFe + `</procInutNFe>`
}

// Consultas (sem assinatura).

// StatusRequest: consStatServ (o serviço está no ar?).
func StatusRequest(env, ufCode int) []byte {
	return []byte(`<consStatServ xmlns="` + nsNFe + `" versao="` + version + `"><tpAmb>` + itoa(env) +
		`</tpAmb><cUF>` + itoa(ufCode) + `</cUF><xServ>STATUS</xServ></consStatServ>`)
}

// ConsultRequest: consSitNFe (a situação de uma nota pela chave).
func ConsultRequest(env int, key string) []byte {
	return []byte(`<consSitNFe xmlns="` + nsNFe + `" versao="` + version + `"><tpAmb>` + itoa(env) +
		`</tpAmb><xServ>CONSULTAR</xServ><chNFe>` + key + `</chNFe></consSitNFe>`)
}

// AuthorizeRequest: enviNFe síncrono (indSinc=1) com uma nota assinada.
func AuthorizeRequest(lot int64, signedNFe []byte) []byte {
	return []byte(`<enviNFe xmlns="` + nsNFe + `" versao="` + version + `"><idLote>` + itoa(int(lot%1e15)) +
		`</idLote><indSinc>1</indSinc>` + stripNS(string(signedNFe)) + `</enviNFe>`)
}

// ReceiptRequest: consReciNFe (o resultado de um lote assíncrono).
func ReceiptRequest(env int, receipt string) []byte {
	return []byte(`<consReciNFe xmlns="` + nsNFe + `" versao="` + version + `"><tpAmb>` + itoa(env) +
		`</tpAmb><nRec>` + escaper.Replace(receipt) + `</nRec></consReciNFe>`)
}

// NFeProc: a nota autorizada (o <NFe> assinado + o <protNFe> da SEFAZ).
func NFeProc(signedNFe []byte, protNFe string) string {
	return `<nfeProc xmlns="` + nsNFe + `" versao="` + version + `">` + stripNS(string(signedNFe)) + protNFe + `</nfeProc>`
}

// stripNS tira o xmlns repetido do primeiro elemento (ele já vem do pai).
func stripNS(s string) string {
	return replaceFirst(s, ` xmlns="`+nsNFe+`"`, "")
}

func replaceFirst(s, old, repl string) string {
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			return s[:i] + repl + s[i+len(old):]
		}
	}
	return s
}
