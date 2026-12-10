// Package sefaz conversa com os web services da SEFAZ (NF-e 4.00, SOAP 1.2
// com o certificado A1 na conexão). Não conhece o banco: recebe as mensagens
// prontas (internal/fiscal/nfe) e devolve o que a SEFAZ respondeu.
//
// O RJ autoriza NF-e e NFC-e no ambiente virtual do RS (SVRS). Os endereços
// ficam na tabela abaixo; SEFAZ_BASE_URL troca todos (testes, SEFAZ falsa).
package sefaz

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Service: um web service da NF-e 4.00.
type Service int

const (
	Authorize Service = iota
	Receipt
	Consult
	Status
	Inutilize
	Event
)

// wsdl: o namespace, a operação e o caminho de cada serviço.
var wsdl = map[Service]struct{ ns, op, path string }{
	Authorize: {"NFeAutorizacao4", "nfeAutorizacaoLote", "NfeAutorizacao/NFeAutorizacao4.asmx"},
	Receipt:   {"NFeRetAutorizacao4", "nfeRetAutorizacaoLote", "NfeRetAutorizacao/NFeRetAutorizacao4.asmx"},
	Consult:   {"NFeConsultaProtocolo4", "nfeConsultaNF", "NfeConsulta/NfeConsulta4.asmx"},
	Status:    {"NFeStatusServico4", "nfeStatusServicoNF", "NfeStatusServico/NfeStatusServico4.asmx"},
	Inutilize: {"NFeInutilizacao4", "nfeInutilizacaoNF", "nfeinutilizacao/nfeinutilizacao4.asmx"},
	Event:     {"NFeRecepcaoEvento4", "nfeRecepcaoEvento", "recepcaoevento/recepcaoevento4.asmx"},
}

// svrs: os servidores do ambiente virtual do RS, por modelo e ambiente
// (1 = produção, 2 = homologação). Conferir no portal da SVRS antes de ligar
// a produção (https://dfe-portal.svrs.rs.gov.br).
var svrs = map[[2]int]string{
	{55, 1}: "https://nfe.svrs.rs.gov.br/ws/",
	{55, 2}: "https://nfe-homologacao.svrs.rs.gov.br/ws/",
	{65, 1}: "https://nfce.svrs.rs.gov.br/ws/",
	{65, 2}: "https://nfce-homologacao.svrs.rs.gov.br/ws/",
}

// svcAN: a SEFAZ Virtual de Contingência do Ambiente Nacional, para onde vai
// a NF-e das UFs da SVRS (o RJ inclusive) quando a SVRS cai. Só autoriza,
// consulta e recebe eventos (não inutiliza).
var svcAN = map[int]string{
	1: "https://www.svc.fazenda.gov.br/",
	2: "https://hom.svc.fazenda.gov.br/",
}

var svcPaths = map[Service]string{
	Authorize: "NFeAutorizacao4/NFeAutorizacao4.asmx",
	Receipt:   "NFeRetAutorizacao4/NFeRetAutorizacao4.asmx",
	Consult:   "NFeConsultaProtocolo4/NFeConsultaProtocolo4.asmx",
	Status:    "NFeStatusServico4/NFeStatusServico4.asmx",
	Event:     "NFeRecepcaoEvento4/NFeRecepcaoEvento4.asmx",
}

// usesSVRS: as UFs (código IBGE) que autorizam na SVRS e que o sistema
// conhece. Hoje só o RJ (33).
var usesSVRS = map[int]bool{33: true}

// ErrUnknownState: a UF do emitente ainda não tem endereço na tabela.
var ErrUnknownState = errors.New("sefaz: no web service address for this state")

// Client chama os serviços. HTTP já traz o certificado A1 na conexão.
type Client struct {
	HTTP    *http.Client
	BaseURL string // vazio = SVRS; senão todos os serviços ficam debaixo dele
	// SVC: a NF-e vai para a contingência (SVC-AN). Com BaseURL, os serviços
	// ficam debaixo de BaseURL/svc/.
	SVC bool
}

// NewHTTPClient: conexão TLS com o certificado A1 (a SEFAZ exige o
// certificado do emitente na conexão). extraCAs: as autoridades da
// ICP-Brasil, se o servidor da SEFAZ usar uma delas (nil = só as do sistema).
func NewHTTPClient(cert tls.Certificate, extraCAs *x509.CertPool, timeout time.Duration) *http.Client {
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, RootCAs: extraCAs}
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{TLSClientConfig: cfg, Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 15 * time.Second},
	}
}

// URL: o endereço de um serviço.
func (c *Client) URL(ufCode, model, env int, s Service) (string, error) {
	if c.SVC && model == 55 {
		path, ok := svcPaths[s]
		if !ok {
			return "", fmt.Errorf("sefaz: service %d not available in SVC", s)
		}
		if c.BaseURL != "" {
			return strings.TrimRight(c.BaseURL, "/") + "/svc/" + path, nil
		}
		if !usesSVRS[ufCode] {
			return "", ErrUnknownState
		}
		return svcAN[env] + path, nil
	}
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/") + "/" + wsdl[s].path, nil
	}
	if !usesSVRS[ufCode] {
		return "", ErrUnknownState
	}
	base, ok := svrs[[2]int{model, env}]
	if !ok {
		return "", fmt.Errorf("sefaz: invalid model/environment %d/%d", model, env)
	}
	return base + wsdl[s].path, nil
}

// TransportError: a SEFAZ não respondeu (rede, tempo esgotado, erro HTTP).
// A nota não foi recusada: dá para tentar de novo.
type TransportError struct{ Err error }

func (e *TransportError) Error() string { return "sefaz: " + e.Err.Error() }
func (e *TransportError) Unwrap() error { return e.Err }

// call manda a mensagem e devolve o XML de dentro do <nfeResultMsg>.
func (c *Client) call(ctx context.Context, ufCode, model, env int, s Service, msg []byte) (string, error) {
	url, err := c.URL(ufCode, model, env, s)
	if err != nil {
		return "", err
	}
	w := wsdl[s]
	ns := "http://www.portalfiscal.inf.br/nfe/wsdl/" + w.ns
	var body bytes.Buffer
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body><nfeDadosMsg xmlns="`)
	body.WriteString(ns)
	body.WriteString(`">`)
	body.Write(msg)
	body.WriteString(`</nfeDadosMsg></soap12:Body></soap12:Envelope>`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="`+ns+"/"+w.op+`"`)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", &TransportError{err}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", &TransportError{err}
	}
	if resp.StatusCode != http.StatusOK {
		return "", &TransportError{fmt.Errorf("HTTP %d: %s", resp.StatusCode, excerpt(raw))}
	}
	inner, ok := innerXML(string(raw), "nfeResultMsg")
	if !ok {
		return "", &TransportError{fmt.Errorf("unexpected answer: %s", excerpt(raw))}
	}
	return inner, nil
}

// ---------------------------------------------------------------------------
// Respostas
// ---------------------------------------------------------------------------

// Result: o código e a mensagem de uma resposta (cStat e xMotivo).
type Result struct {
	Code   int
	Reason string
}

func (r Result) String() string { return strconv.Itoa(r.Code) + " - " + r.Reason }

// Protocol: o protocolo de uma nota (protNFe).
type Protocol struct {
	Result
	Key    string
	Number string // nProt (vazio se recusada)
	At     time.Time
	Raw    string // o <protNFe> como veio, para o nfeProc
}

// Authorized: 100 autorizada; 150 autorizada fora de prazo.
func (p Protocol) Authorized() bool { return p.Code == 100 || p.Code == 150 }

// Denied: denegada (o número foi usado e a nota não vale).
func (p Protocol) Denied() bool {
	switch p.Code {
	case 110, 205, 301, 302, 303:
		return true
	}
	return false
}

// AuthorizeResult: o retorno do lote (retEnviNFe ou retConsReciNFe).
type AuthorizeResult struct {
	Lot      Result
	Receipt  string    // nRec, quando o lote ficou para depois (103)
	Protocol *Protocol // o resultado da nota, quando já veio
}

// Pending: o lote foi recebido e ainda está sendo processado.
func (r AuthorizeResult) Pending() bool { return r.Lot.Code == 103 || r.Lot.Code == 105 }

// Unavailable: o serviço está fora (108 paralisado momentaneamente, 109
// sem previsão) ou consumo indevido (656): tentar mais tarde.
func Unavailable(code int) bool { return code == 108 || code == 109 || code == 656 }

type protXML struct {
	CStat    int    `xml:"infProt>cStat"`
	XMotivo  string `xml:"infProt>xMotivo"`
	ChNFe    string `xml:"infProt>chNFe"`
	NProt    string `xml:"infProt>nProt"`
	DhRecbto string `xml:"infProt>dhRecbto"`
}

func parseProt(s string) (*Protocol, error) {
	raw, ok := element(s, "protNFe")
	if !ok {
		return nil, nil
	}
	var p protXML
	if err := xml.Unmarshal([]byte(raw), &p); err != nil {
		return nil, err
	}
	at, _ := time.Parse(time.RFC3339, p.DhRecbto)
	return &Protocol{Result: Result{p.CStat, p.XMotivo}, Key: p.ChNFe, Number: p.NProt, At: at, Raw: raw}, nil
}

// Authorize manda o enviNFe (síncrono) e devolve o protocolo, ou o recibo se
// a SEFAZ deixou o lote para depois.
func (c *Client) Authorize(ctx context.Context, ufCode, model, env int, msg []byte) (AuthorizeResult, error) {
	return c.lot(ctx, ufCode, model, env, Authorize, msg)
}

// Receipt consulta o resultado de um lote assíncrono pelo recibo.
func (c *Client) Receipt(ctx context.Context, ufCode, model, env int, msg []byte) (AuthorizeResult, error) {
	return c.lot(ctx, ufCode, model, env, Receipt, msg)
}

func (c *Client) lot(ctx context.Context, ufCode, model, env int, s Service, msg []byte) (AuthorizeResult, error) {
	inner, err := c.call(ctx, ufCode, model, env, s, msg)
	if err != nil {
		return AuthorizeResult{}, err
	}
	var r struct {
		CStat   int    `xml:"cStat"`
		XMotivo string `xml:"xMotivo"`
		NRec    string `xml:"infRec>nRec"`
		NRec2   string `xml:"nRec"`
	}
	if err := xml.Unmarshal([]byte(inner), &r); err != nil {
		return AuthorizeResult{}, &TransportError{err}
	}
	out := AuthorizeResult{Lot: Result{r.CStat, r.XMotivo}, Receipt: r.NRec}
	if out.Receipt == "" {
		out.Receipt = r.NRec2
	}
	if out.Protocol, err = parseProt(inner); err != nil {
		return out, &TransportError{err}
	}
	return out, nil
}

// ConsultResult: a situação da nota (retConsSitNFe), com os eventos que a
// SEFAZ tem registrados para ela (cancelamento, cartas de correção).
type ConsultResult struct {
	Result
	Protocol *Protocol
	Events   []RegisteredEvent
}

// RegisteredEvent: um evento da nota como a consulta devolve (procEventoNFe).
type RegisteredEvent struct {
	Type     string // tpEvento: 110111 cancelamento, 110110 carta de correção
	Seq      int    // nSeqEvento
	Result          // cStat do retorno do evento (135/136/155 = registrado)
	Protocol string // nProt
	Raw      string // o <procEventoNFe> inteiro, para guardar
}

// Registered: o evento valeu.
func (e RegisteredEvent) Registered() bool { return e.Code == 135 || e.Code == 136 || e.Code == 155 }

// Find: o evento registrado de um tipo e sequência (nil se não houver).
func (r ConsultResult) Find(eventType string, seq int) *RegisteredEvent {
	for i := range r.Events {
		if e := &r.Events[i]; e.Type == eventType && e.Seq == seq && e.Registered() {
			return e
		}
	}
	return nil
}

// Duplicate: a SEFAZ recusou o evento porque ele já existe (573) ou porque a
// nota já não está autorizada (580, cancelamento repetido). Quando a resposta
// do primeiro envio se perdeu, a consulta da nota traz o evento.
func Duplicate(code int) bool { return code == 573 || code == 580 }

// InutilizationDuplicate: já existe inutilização com a mesma faixa (563).
func InutilizationDuplicate(code int) bool { return code == 563 }

// Consult: a situação de uma nota pela chave. 100/150 com o protocolo =
// autorizada; 101 = cancelada; 217 = a SEFAZ não conhece a nota.
func (c *Client) Consult(ctx context.Context, ufCode, model, env int, msg []byte) (ConsultResult, error) {
	inner, err := c.call(ctx, ufCode, model, env, Consult, msg)
	if err != nil {
		return ConsultResult{}, err
	}
	var r struct {
		CStat   int    `xml:"cStat"`
		XMotivo string `xml:"xMotivo"`
	}
	if err := xml.Unmarshal([]byte(inner), &r); err != nil {
		return ConsultResult{}, &TransportError{err}
	}
	out := ConsultResult{Result: Result{r.CStat, r.XMotivo}}
	if out.Protocol, err = parseProt(inner); err != nil {
		return out, &TransportError{err}
	}
	out.Events = parseEvents(inner)
	return out, nil
}

// parseEvents: os <procEventoNFe> da consulta.
func parseEvents(s string) []RegisteredEvent {
	var out []RegisteredEvent
	for rest := s; ; {
		raw, ok := element(rest, "procEventoNFe")
		if !ok {
			return out
		}
		rest = rest[strings.Index(rest, raw)+len(raw):]
		var e struct {
			Type    string `xml:"evento>infEvento>tpEvento"`
			Seq     int    `xml:"evento>infEvento>nSeqEvento"`
			CStat   int    `xml:"retEvento>infEvento>cStat"`
			XMotivo string `xml:"retEvento>infEvento>xMotivo"`
			NProt   string `xml:"retEvento>infEvento>nProt"`
		}
		if xml.Unmarshal([]byte(raw), &e) != nil {
			continue
		}
		out = append(out, RegisteredEvent{Type: e.Type, Seq: e.Seq, Result: Result{e.CStat, e.XMotivo}, Protocol: e.NProt, Raw: raw})
	}
}

// Status: o serviço está no ar? (107 = em operação).
func (c *Client) Status(ctx context.Context, ufCode, model, env int, msg []byte) (Result, error) {
	inner, err := c.call(ctx, ufCode, model, env, Status, msg)
	if err != nil {
		return Result{}, err
	}
	var r struct {
		CStat   int    `xml:"cStat"`
		XMotivo string `xml:"xMotivo"`
	}
	if err := xml.Unmarshal([]byte(inner), &r); err != nil {
		return Result{}, &TransportError{err}
	}
	return Result{r.CStat, r.XMotivo}, nil
}

// EventResult: o retorno de um evento.
type EventResult struct {
	Lot      Result // 128 = lote processado
	Event    Result // 135/136 registrado; 155 cancelamento fora de prazo
	Protocol string
	Raw      string // o <retEvento>, para o procEventoNFe
}

// Registered: o evento valeu.
func (r EventResult) Registered() bool {
	return r.Event.Code == 135 || r.Event.Code == 136 || r.Event.Code == 155
}

// SendEvent manda o envEvento.
func (c *Client) SendEvent(ctx context.Context, ufCode, model, env int, msg []byte) (EventResult, error) {
	inner, err := c.call(ctx, ufCode, model, env, Event, msg)
	if err != nil {
		return EventResult{}, err
	}
	var r struct {
		CStat   int    `xml:"cStat"`
		XMotivo string `xml:"xMotivo"`
		Ev      struct {
			CStat   int    `xml:"infEvento>cStat"`
			XMotivo string `xml:"infEvento>xMotivo"`
			NProt   string `xml:"infEvento>nProt"`
		} `xml:"retEvento"`
	}
	if err := xml.Unmarshal([]byte(inner), &r); err != nil {
		return EventResult{}, &TransportError{err}
	}
	raw, _ := element(inner, "retEvento")
	return EventResult{Lot: Result{r.CStat, r.XMotivo}, Event: Result{r.Ev.CStat, r.Ev.XMotivo}, Protocol: r.Ev.NProt, Raw: raw}, nil
}

// InutilizeResult: o retorno da inutilização (102 = homologada).
type InutilizeResult struct {
	Result
	Protocol string
	Raw      string // o <retInutNFe>, para o procInutNFe
}

// SendInutilization manda o inutNFe.
func (c *Client) SendInutilization(ctx context.Context, ufCode, model, env int, msg []byte) (InutilizeResult, error) {
	inner, err := c.call(ctx, ufCode, model, env, Inutilize, msg)
	if err != nil {
		return InutilizeResult{}, err
	}
	var r struct {
		CStat   int    `xml:"infInut>cStat"`
		XMotivo string `xml:"infInut>xMotivo"`
		NProt   string `xml:"infInut>nProt"`
	}
	if err := xml.Unmarshal([]byte(inner), &r); err != nil {
		return InutilizeResult{}, &TransportError{err}
	}
	raw, _ := element(inner, "retInutNFe")
	return InutilizeResult{Result: Result{r.CStat, r.XMotivo}, Protocol: r.NProt, Raw: raw}, nil
}

// ---------------------------------------------------------------------------
// Auxiliares de texto
// ---------------------------------------------------------------------------

// element: o elemento inteiro (<name ...>...</name>), como veio.
func element(s, name string) (string, bool) {
	start := indexTag(s, name)
	if start < 0 {
		return "", false
	}
	end := strings.Index(s[start:], "</"+name+">")
	if end < 0 {
		return "", false
	}
	return s[start : start+end+len("</"+name+">")], true
}

// innerXML: o conteúdo de dentro do elemento, com ou sem prefixo
// (<nfeResultMsg> ou <ns2:nfeResultMsg>).
func innerXML(s, name string) (string, bool) {
	re := regexp.MustCompile(`<(?:[A-Za-z0-9_]+:)?` + name + `(?:\s[^>]*)?>([\s\S]*?)</(?:[A-Za-z0-9_]+:)?` + name + `>`)
	m := re.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// indexTag acha "<name" seguido de espaço ou ">" (e não "<nameOutro").
func indexTag(s, name string) int {
	for i := 0; ; {
		j := strings.Index(s[i:], "<"+name)
		if j < 0 {
			return -1
		}
		k := i + j + 1 + len(name)
		if k < len(s) && (s[k] == ' ' || s[k] == '>' || s[k] == '/') {
			return i + j
		}
		i = k
	}
}

func excerpt(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
