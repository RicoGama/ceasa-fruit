package fiscal

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/certificate"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal/nfe"
	"github.com/RicoGama/ceasa-fruit/api/internal/fiscal/sefaz"
	"github.com/RicoGama/ceasa-fruit/api/internal/mail"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/secrets"
)

// ---------------------------------------------------------------------------
// Etapa 5c: a conversa com a SEFAZ.
//
// Transmitir: na mesma transação, toma o número, monta e assina a nota e
// põe na fila (River). O job manda para a SEFAZ e grava o resultado; se a
// SEFAZ não responder, a fila tenta de novo, e antes de reenviar consulta a
// chave (a nota pode ter sido autorizada sem a resposta chegar). Nada se
// perde e nada é autorizado duas vezes.
//
// Cancelar, carta de correção, inutilizar e o status do serviço são na hora
// (a pessoa espera a resposta na tela).
// ---------------------------------------------------------------------------

// SefazConfig: como chegar na SEFAZ.
type SefazConfig struct {
	BaseURL string         // vazio = os endereços oficiais (SVRS); senão uma SEFAZ de teste
	RootCAs *x509.CertPool // nil = as autoridades do sistema (+ ICP-Brasil, se configurado)
	Timeout time.Duration  // padrão 60s
}

// Service: o que a conversa com a SEFAZ precisa. A API e o worker usam o mesmo.
type Service struct {
	DB     postgres.DB
	Box    *secrets.Box
	Sefaz  SefazConfig
	Logger *slog.Logger
	Mailer mail.Mailer // envia a nota ao cliente (nil = não envia)
}

// Enqueuer põe um job na fila dentro da transação (a fila do River).
type Enqueuer interface {
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs) error
}

// QueueFiscal: a fila das notas (separada dos e-mails).
const QueueFiscal = "fiscal"

// TransmitArgs: transmitir uma nota.
type TransmitArgs struct {
	InvoiceID int64 `json:"invoiceId"`
}

// Kind identifica o job no River.
func (TransmitArgs) Kind() string { return "transmit_invoice" }

// InsertOpts: fila própria, muitas tentativas e um job só por nota. As
// tentativas cobrem pouco mais de 24 horas: o prazo da NFC-e emitida em
// contingência offline chegar na SEFAZ.
func (TransmitArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueFiscal, MaxAttempts: 60, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// TransmitWorker executa o job.
type TransmitWorker struct {
	river.WorkerDefaults[TransmitArgs]
	Service *Service
}

// Work transmite (ou confere) a nota.
func (w *TransmitWorker) Work(ctx context.Context, job *river.Job[TransmitArgs]) error {
	return w.Service.Transmit(ctx, job.Args.InvoiceID, job.Attempt)
}

// Timeout: uma tentativa travada é cancelada em 3 minutos.
func (w *TransmitWorker) Timeout(*river.Job[TransmitArgs]) time.Duration { return 3 * time.Minute }

// NextRetry: tenta logo e vai espaçando: 10s, 30s, 1min, 2min, 5min, depois
// a cada 10min até completar uma hora e a cada 30min daí em diante (60
// tentativas ≈ 25 horas).
func (w *TransmitWorker) NextRetry(job *river.Job[TransmitArgs]) time.Time {
	return time.Now().Add(retryDelay(job.Attempt))
}

func retryDelay(attempt int) time.Duration {
	steps := []time.Duration{10 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute}
	switch {
	case attempt-1 < len(steps):
		return steps[attempt-1]
	case attempt <= 11:
		return 10 * time.Minute
	}
	return 30 * time.Minute
}

// Workers registra os workers da nota na fila.
func (s *Service) Workers(w *river.Workers) {
	river.AddWorker(w, &TransmitWorker{Service: s})
	river.AddWorker(w, &EmailInvoiceWorker{Service: s})
}

// ---------------------------------------------------------------------------
// Cliente da SEFAZ
// ---------------------------------------------------------------------------

// emitter: o que vai em toda mensagem (UF, CNPJ, ambiente) e o cliente com o
// certificado.
type emitter struct {
	ufCode int
	cnpj   string
	env    int
	cert   *certificate.Parsed
	client *sefaz.Client
}

func envCode(environment string) int {
	if environment == "production" {
		return nfe.Production
	}
	return nfe.Homologation
}

func (s *Service) emitter(ctx context.Context, tx postgres.Tx, environment string) (*emitter, error) {
	company, err := tx.GetInvoiceCompany(ctx)
	if err != nil {
		return nil, err
	}
	if company.StateIbge == nil {
		return nil, errNoIBGEState
	}
	if company.Document == nil {
		return nil, errors.New("the company has no CNPJ")
	}
	cert, err := certificate.Load(ctx, tx, s.Box, time.Now())
	if err != nil {
		return nil, err
	}
	chain := [][]byte{cert.Certificate.Raw}
	for _, c := range cert.Chain {
		chain = append(chain, c.Raw)
	}
	timeout := s.Sefaz.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	httpClient := sefaz.NewHTTPClient(tls.Certificate{Certificate: chain, PrivateKey: cert.Key, Leaf: cert.Certificate}, s.Sefaz.RootCAs, timeout)
	return &emitter{
		ufCode: int(*company.StateIbge), cnpj: *company.Document, env: envCode(environment), cert: cert,
		client: &sefaz.Client{HTTP: httpClient, BaseURL: s.Sefaz.BaseURL},
	}, nil
}

// ---------------------------------------------------------------------------
// Transmissão (o job)
// ---------------------------------------------------------------------------

// Transmit manda a nota "processing" para a SEFAZ e grava o resultado.
// attempt > 1: uma tentativa anterior falhou no meio; consulta antes de
// reenviar. Devolve erro só quando vale tentar de novo.
func (s *Service) Transmit(ctx context.Context, invoiceID int64, attempt int) error {
	var inv db.GetInvoiceRow
	var em *emitter
	err := s.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		if inv, err = tx.GetInvoice(ctx, invoiceID); err != nil {
			return err
		}
		if inv.Status != "processing" {
			return nil
		}
		em, err = s.emitter(ctx, tx, inv.Environment)
		return err
	})
	if em != nil && inv.EmissionType == nfe.EmissionSVCAN {
		em.client.SVC = true // NF-e em contingência: vai para a SVC-AN
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // a nota sumiu: nada a fazer
	}
	if err != nil {
		return s.retry(ctx, invoiceID, err)
	}
	if inv.Status != "processing" || inv.AccessKey == nil || inv.Xml == nil {
		return nil
	}
	model, key := int(inv.Model), *inv.AccessKey
	signed := []byte(*inv.Xml)

	// Uma tentativa anterior pode ter chegado na SEFAZ sem a resposta voltar.
	if attempt > 1 {
		cs, err := em.client.Consult(ctx, em.ufCode, model, em.env, nfe.ConsultRequest(em.env, key))
		if err != nil {
			return s.retry(ctx, invoiceID, err)
		}
		if p := cs.Protocol; p != nil && (p.Authorized() || p.Denied()) {
			return s.finish(ctx, invoiceID, signed, p)
		}
	}

	res, err := em.client.Authorize(ctx, em.ufCode, model, em.env, nfe.AuthorizeRequest(invoiceID, signed))
	if err != nil {
		return s.retry(ctx, invoiceID, err)
	}
	// Lote assíncrono: espera um pouco pelo resultado.
	for i := 0; i < 5 && res.Pending() && res.Receipt != ""; i++ {
		select {
		case <-ctx.Done():
			return s.retry(ctx, invoiceID, ctx.Err())
		case <-time.After(2 * time.Second):
		}
		if res, err = em.client.Receipt(ctx, em.ufCode, model, em.env, nfe.ReceiptRequest(em.env, res.Receipt)); err != nil {
			return s.retry(ctx, invoiceID, err)
		}
	}
	switch {
	case res.Pending():
		return s.retry(ctx, invoiceID, fmt.Errorf("SEFAZ ainda processando o lote (%s)", res.Lot))
	case sefaz.Unavailable(res.Lot.Code):
		return s.retry(ctx, invoiceID, fmt.Errorf("SEFAZ fora do ar: %s", res.Lot))
	case res.Protocol == nil:
		// O lote inteiro foi recusado (ex.: 225 falha no schema).
		return s.finish(ctx, invoiceID, signed, &sefaz.Protocol{Result: res.Lot})
	case res.Protocol.Code == 539 && inv.ReplacedKey != nil && inv.ReplacedXml != nil:
		// Contingência: a SEFAZ já tem esta nota com outra chave, a da
		// tentativa normal, cuja resposta se perdeu. Vale a normal.
		normal := *em.client
		normal.SVC = false
		cs, err := normal.Consult(ctx, em.ufCode, model, em.env, nfe.ConsultRequest(em.env, *inv.ReplacedKey))
		if err != nil {
			return s.retry(ctx, invoiceID, err)
		}
		if p := cs.Protocol; p != nil && (p.Authorized() || p.Denied()) {
			if err := s.DB.InTx(ctx, func(tx postgres.Tx) error {
				_, err := tx.RevertInvoiceContingency(ctx, invoiceID)
				return err
			}); err != nil {
				return err
			}
			return s.finish(ctx, invoiceID, []byte(*inv.ReplacedXml), p)
		}
		return s.finish(ctx, invoiceID, signed, res.Protocol)
	case res.Protocol.Code == 204:
		// Duplicidade: a nota já tinha chegado. A consulta traz o protocolo.
		cs, err := em.client.Consult(ctx, em.ufCode, model, em.env, nfe.ConsultRequest(em.env, key))
		if err != nil {
			return s.retry(ctx, invoiceID, err)
		}
		if cs.Protocol != nil {
			return s.finish(ctx, invoiceID, signed, cs.Protocol)
		}
		return s.finish(ctx, invoiceID, signed, res.Protocol)
	}
	return s.finish(ctx, invoiceID, signed, res.Protocol)
}

// finish grava o resultado: autorizada, denegada ou rejeitada.
func (s *Service) finish(ctx context.Context, invoiceID int64, signed []byte, p *sefaz.Protocol) error {
	reason := p.String()
	params := db.FinishInvoiceTransmissionParams{ID: invoiceID, StatusReason: &reason}
	switch {
	case p.Authorized():
		proc := nfe.NFeProc(signed, p.Raw)
		at := p.At
		params.Status, params.Protocol, params.Xml, params.AuthorizedAt = "authorized", &p.Number, &proc, &at
	case p.Denied():
		params.Status = "denied"
		if p.Number != "" {
			params.Protocol = &p.Number
		}
		if p.Raw != "" {
			proc := nfe.NFeProc(signed, p.Raw)
			params.Xml = &proc
		}
	default:
		params.Status = "rejected"
	}
	return s.DB.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.FinishInvoiceTransmission(ctx, params)
		if err != nil || n == 0 || params.Status != "authorized" {
			return err
		}
		return autoEmail(ctx, tx, invoiceID)
	})
}

// retry anota o erro na nota (a tela mostra "tentando de novo") e devolve o
// erro para a fila tentar mais tarde.
func (s *Service) retry(ctx context.Context, invoiceID int64, cause error) error {
	msg := sefazErrorText(cause)
	if err := s.DB.InTx(context.WithoutCancel(ctx), func(tx postgres.Tx) error {
		return tx.SetInvoiceLastError(ctx, db.SetInvoiceLastErrorParams{ID: invoiceID, LastError: &msg})
	}); err != nil && s.Logger != nil {
		s.Logger.Error("fiscal: could not save transmission error", "invoice", invoiceID, "error", err)
	}
	return cause
}

// sefazErrorText: a falha em português, para a tela.
func sefazErrorText(err error) string {
	var te *sefaz.TransportError
	switch {
	case errors.As(err, &te):
		return "A SEFAZ não respondeu (" + shorten(te.Err.Error()) + "). Tentando de novo."
	case errors.Is(err, certificate.ErrNoCertificate), errors.Is(err, certificate.ErrExpired):
		return "Certificado digital ausente ou vencido. A nota vai assim que o certificado for trocado."
	case errors.Is(err, sefaz.ErrUnknownState):
		return "A UF da empresa ainda não tem endereço da SEFAZ no sistema."
	}
	return shorten(err.Error()) + ". Tentando de novo."
}

func shorten(s string) string {
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type transmitOutput struct{ Body Invoice }

type cancelInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason string `json:"reason" minLength:"15" maxLength:"255" doc:"Why the invoice is cancelled (15 to 255 characters)"`
	}
}

type correctionInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Text string `json:"text" minLength:"15" maxLength:"1000" doc:"The correction (15 to 1000 characters)"`
	}
}

type inutilizeInput struct {
	Body struct {
		Model  int16  `json:"model" enum:"55,65"`
		Series int16  `json:"series" minimum:"0" maximum:"999"`
		First  int32  `json:"first" minimum:"1" maximum:"999999999"`
		Last   int32  `json:"last" minimum:"1" maximum:"999999999"`
		Reason string `json:"reason" minLength:"15" maxLength:"255"`
	}
}

// Inutilization: um intervalo inutilizado.
type Inutilization struct {
	ID          int64     `json:"id"`
	Environment string    `json:"environment" enum:"homologation,production"`
	Model       int16     `json:"model"`
	Series      int16     `json:"series"`
	First       int32     `json:"first"`
	Last        int32     `json:"last"`
	Reason      string    `json:"reason"`
	Protocol    string    `json:"protocol"`
	CreatedBy   *string   `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

type inutilizationOutput struct{ Body Inutilization }

type inutilizationsOutput struct {
	Body struct {
		Items []Inutilization `json:"items"`
	}
}

// ServiceStatus: o serviço de autorização de um modelo está no ar?
type ServiceStatus struct {
	Model       int16  `json:"model"`
	Environment string `json:"environment" enum:"homologation,production"`
	Online      bool   `json:"online"`
	Message     string `json:"message"`
}

type statusOutput struct {
	Body struct {
		Items []ServiceStatus `json:"items"`
	}
}

func registerSefaz(api huma.API, h *handler, tags []string) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "transmit-invoice", Method: http.MethodPost, Path: "/invoices/{id}/transmit",
		Summary:     "Send the invoice to SEFAZ",
		Description: "Takes the number, signs and queues the invoice. The result (authorized, rejected) arrives in a few seconds; if SEFAZ is down, the queue keeps trying.",
		Tags:        tags,
	}, auth.InvoicesEdit), h.transmit)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "cancel-invoice", Method: http.MethodPost, Path: "/invoices/{id}/cancel",
		Summary: "Cancel an authorized invoice at SEFAZ", Tags: tags,
	}, auth.InvoicesEdit), h.cancel)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "correct-invoice", Method: http.MethodPost, Path: "/invoices/{id}/corrections",
		Summary: "Correction letter (CC-e) for an authorized NF-e", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.InvoicesEdit), h.correct)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "download-invoice-xml", Method: http.MethodGet, Path: "/invoices/{id}/xml",
		Summary: "The authorized invoice XML (nfeProc)", Tags: tags,
	}, auth.InvoicesView), h.downloadXML)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "inutilize-numbers", Method: http.MethodPost, Path: "/fiscal/inutilizations",
		Summary: "Inutilize invoice numbers that will not be used", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.InvoicesEdit), h.inutilize)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-inutilizations", Method: http.MethodGet, Path: "/fiscal/inutilizations",
		Summary: "Inutilized number ranges", Tags: tags,
	}, auth.InvoicesView), h.inutilizations)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "sefaz-status", Method: http.MethodGet, Path: "/fiscal/sefaz-status",
		Summary: "Is the SEFAZ authorization service online?", Tags: tags,
	}, auth.InvoicesView), h.sefazStatus)
}

func (h *handler) transmit(ctx context.Context, in *invoiceIDInput) (*transmitOutput, error) {
	if h.queue == nil {
		return nil, huma.Error503ServiceUnavailable("the job queue is not configured")
	}
	var out Invoice
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		locked, err := tx.LockInvoice(ctx, in.ID)
		if err != nil {
			return mapError(err)
		}
		if locked.Status != "draft" {
			return huma.Error409Conflict("only a draft invoice can be transmitted")
		}
		inv, err := tx.GetInvoice(ctx, in.ID)
		if err != nil {
			return err
		}
		number := derefInt(inv.Number)
		if number == 0 {
			if number, err = tx.TakeInvoiceNumber(ctx, db.TakeInvoiceNumberParams{Environment: inv.Environment, Model: inv.Model, Series: inv.Series}); err != nil {
				return err
			}
		}
		code, err := numericCode(number)
		if err != nil {
			return err
		}
		at := time.Now()
		d, err := assemble(ctx, tx, h.svc.Box, inv, number, code, at)
		if err != nil {
			return xmlError(err)
		}
		cert, err := certificate.Load(ctx, tx, h.svc.Box, at)
		if err != nil {
			return xmlError(err)
		}
		signed, err := nfe.Sign(d, cert.Key, cert.Certificate)
		if err != nil {
			return xmlError(err)
		}
		xml := string(signed.XML)
		n, err := tx.StartInvoiceTransmission(ctx, db.StartInvoiceTransmissionParams{
			ID: in.ID, Number: &number, AccessKey: &signed.Key, Xml: &xml, IssuedAt: &at,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return huma.Error409Conflict("only a draft invoice can be transmitted")
		}
		if err := h.queue.InsertTx(ctx, tx.Raw, TransmitArgs{InvoiceID: in.ID}); err != nil {
			return err
		}
		out, err = loadInvoice(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &transmitOutput{Body: out}, nil
}

// sefazCallError: a resposta da API quando a SEFAZ não atende ou recusa.
func sefazCallError(err error) error {
	var te *sefaz.TransportError
	switch {
	case errors.As(err, &te):
		return huma.Error503ServiceUnavailable("SEFAZ did not answer: try again in a few minutes")
	case errors.Is(err, sefaz.ErrUnknownState):
		return huma.Error409Conflict("no SEFAZ address for the company state")
	}
	return xmlError(err)
}

// refused: a SEFAZ recusou o pedido ("SEFAZ: 573 - Duplicidade de evento").
func refused(r sefaz.Result) error {
	return huma.Error422UnprocessableEntity("SEFAZ: " + r.String())
}

func (h *handler) cancel(ctx context.Context, in *cancelInput) (*invoiceOutput, error) {
	return h.event(ctx, in.ID, nfe.EventCancel, strings.TrimSpace(in.Body.Reason))
}

func (h *handler) correct(ctx context.Context, in *correctionInput) (*invoiceOutput, error) {
	return h.event(ctx, in.ID, nfe.EventCorrection, strings.TrimSpace(in.Body.Text))
}

// event: cancelamento ou carta de correção. A chamada à SEFAZ fica fora da
// transação (não segura o banco esperando a rede); o resultado é gravado
// depois, conferindo que a nota continua autorizada.
func (h *handler) event(ctx context.Context, id int64, eventType, text string) (*invoiceOutput, error) {
	kind := "cancellation"
	if eventType == nfe.EventCorrection {
		kind = "correction"
	}
	if len([]rune(text)) < 15 {
		return nil, fieldError("body", "the text must have at least 15 characters", text)
	}
	var inv db.GetInvoiceRow
	var em *emitter
	var seq int32 = 1
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		if inv, err = tx.GetInvoice(ctx, id); err != nil {
			return mapError(err)
		}
		if inv.Status != "authorized" || inv.AccessKey == nil || inv.Protocol == nil {
			return huma.Error409Conflict("only an authorized invoice accepts this")
		}
		if kind == "correction" {
			if inv.Model != nfe.ModelNFe {
				return huma.Error409Conflict("the correction letter is only for NF-e (model 55)")
			}
			if seq, err = tx.NextInvoiceEventSeq(ctx, db.NextInvoiceEventSeqParams{InvoiceID: id, Kind: kind}); err != nil {
				return err
			}
			if seq > 20 {
				return huma.Error409Conflict("this invoice already has 20 correction letters")
			}
		}
		em, err = h.svc.emitter(ctx, tx, inv.Environment)
		return err
	})
	if err != nil {
		return nil, sefazCallError(err)
	}
	signed, err := nfe.SignEvent(nfe.Event{
		Type: eventType, UFCode: em.ufCode, Environment: em.env, CNPJ: em.cnpj, Key: *inv.AccessKey,
		Seq: int(seq), At: time.Now(), Protocol: *inv.Protocol, Text: text,
	}, time.Now().UnixMilli(), em.cert.Key, em.cert.Certificate)
	if err != nil {
		return nil, fieldError("body", err.Error(), text)
	}
	res, err := em.client.SendEvent(ctx, em.ufCode, int(inv.Model), em.env, signed.Envelope)
	if err != nil {
		return nil, sefazCallError(err)
	}
	// O que vai para o banco: o protocolo e o procEventoNFe.
	protocol, procXML := res.Protocol, ""
	if res.Registered() {
		procXML = nfe.EventProc(signed.Evento, res.Raw)
	} else {
		// Duplicidade: um envio anterior chegou na SEFAZ, mas a resposta se
		// perdeu (ou o servidor caiu antes de gravar). A consulta da nota
		// traz o evento registrado: grava o que a SEFAZ tem.
		found := (*sefaz.RegisteredEvent)(nil)
		if sefaz.Duplicate(res.Event.Code) {
			cs, err := em.client.Consult(ctx, em.ufCode, int(inv.Model), em.env, nfe.ConsultRequest(em.env, *inv.AccessKey))
			if err != nil {
				return nil, sefazCallError(err)
			}
			found = cs.Find(eventType, int(seq))
		}
		if found == nil {
			if res.Event.Code == 0 {
				return nil, refused(res.Lot)
			}
			return nil, refused(res.Event)
		}
		protocol, procXML = found.Protocol, found.Raw
	}
	var out Invoice
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := tx.CreateInvoiceEvent(ctx, db.CreateInvoiceEventParams{
			InvoiceID: id, Kind: kind, Seq: int16(seq), Text: text, Protocol: protocol,
			Xml: procXML, CreatedBy: actor(ctx),
		}); err != nil {
			return err
		}
		if kind == "cancellation" {
			if _, err := tx.SetInvoiceStatus(ctx, db.SetInvoiceStatusParams{ID: id, Status: "cancelled", FromStatus: "authorized",
				StatusReason: &text}); err != nil {
				return err
			}
		}
		var err error
		out, err = loadInvoice(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &invoiceOutput{Body: out}, nil
}

func (h *handler) downloadXML(ctx context.Context, in *invoiceIDInput) (*xmlOutput, error) {
	var x db.GetInvoiceXMLRow
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		x, err = tx.GetInvoiceXML(ctx, in.ID)
		return mapError(err)
	})
	if err != nil {
		return nil, err
	}
	if (x.Status != "authorized" && x.Status != "cancelled" && x.Status != "denied") || x.Xml == nil || x.AccessKey == nil {
		return nil, huma.Error409Conflict("the invoice has no authorized XML")
	}
	return &xmlOutput{
		ContentType:        "application/xml",
		ContentDisposition: fmt.Sprintf(`attachment; filename="%s-nfe.xml"`, *x.AccessKey),
		Body:               append([]byte(`<?xml version="1.0" encoding="UTF-8"?>`), *x.Xml...),
	}, nil
}

func (h *handler) inutilize(ctx context.Context, in *inutilizeInput) (*inutilizationOutput, error) {
	b := in.Body
	if b.Last < b.First {
		return nil, fieldError("body.last", "the last number must not be below the first", b.Last)
	}
	if b.Last-b.First >= 10000 {
		return nil, fieldError("body.last", "at most 10000 numbers at a time", b.Last)
	}
	reason := strings.TrimSpace(b.Reason)
	var environment string
	var em *emitter
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		settings, err := tx.GetFiscalSettings(ctx)
		if err != nil {
			return err
		}
		environment = settings.Environment
		used, err := tx.CountUsedNumbers(ctx, db.CountUsedNumbersParams{Environment: environment, Model: b.Model, Series: b.Series,
			FirstNumber: &b.First, LastNumber: &b.Last})
		if err != nil {
			return err
		}
		if used > 0 {
			return huma.Error409Conflict("some of these numbers were already sent to SEFAZ")
		}
		em, err = h.svc.emitter(ctx, tx, environment)
		return err
	})
	if err != nil {
		return nil, sefazCallError(err)
	}
	signed, err := nfe.SignInutilization(nfe.Inutilization{UFCode: em.ufCode, Environment: em.env, CNPJ: em.cnpj, Model: int(b.Model),
		Series: int(b.Series), First: int(b.First), Last: int(b.Last), Year: time.Now().Year(), Reason: reason}, em.cert.Key, em.cert.Certificate)
	if err != nil {
		return nil, fieldError("body", err.Error(), b)
	}
	res, err := em.client.SendInutilization(ctx, em.ufCode, int(b.Model), em.env, signed.Envelope)
	if err != nil {
		return nil, sefazCallError(err)
	}
	// 563: já existe inutilização desta mesma faixa (o envio anterior chegou na
	// SEFAZ e a resposta se perdeu): grava com o retorno que veio.
	if res.Code != 102 && !sefaz.InutilizationDuplicate(res.Code) {
		return nil, refused(res.Result)
	}
	var out Inutilization
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		id, err := tx.CreateInutilization(ctx, db.CreateInutilizationParams{Environment: environment, Model: b.Model, Series: b.Series,
			FirstNumber: b.First, LastNumber: b.Last, Reason: reason, Protocol: res.Protocol,
			Xml: nfe.InutilizationProc(string(signed.Envelope), res.Raw), CreatedBy: actor(ctx)})
		if err != nil {
			return err
		}
		if err := tx.MarkInvoicesInutilized(ctx, db.MarkInvoicesInutilizedParams{Environment: environment, Model: b.Model, Series: b.Series,
			FirstNumber: &b.First, LastNumber: &b.Last}); err != nil {
			return err
		}
		out = Inutilization{ID: id, Environment: environment, Model: b.Model, Series: b.Series, First: b.First, Last: b.Last,
			Reason: reason, Protocol: res.Protocol, CreatedAt: time.Now()}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &inutilizationOutput{Body: out}, nil
}

func (h *handler) inutilizations(ctx context.Context, _ *struct{}) (*inutilizationsOutput, error) {
	out := &inutilizationsOutput{}
	out.Body.Items = []Inutilization{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListInutilizations(ctx)
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, Inutilization{ID: r.ID, Environment: r.Environment, Model: r.Model, Series: r.Series,
				First: r.FirstNumber, Last: r.LastNumber, Reason: r.Reason, Protocol: r.Protocol, CreatedBy: r.CreatedByName, CreatedAt: r.CreatedAt})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) sefazStatus(ctx context.Context, _ *struct{}) (*statusOutput, error) {
	var environment string
	var em *emitter
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		settings, err := tx.GetFiscalSettings(ctx)
		if err != nil {
			return err
		}
		environment = settings.Environment
		em, err = h.svc.emitter(ctx, tx, environment)
		return err
	})
	if err != nil {
		return nil, sefazCallError(err)
	}
	out := &statusOutput{}
	for _, model := range []int16{nfe.ModelNFe, nfe.ModelNFCe} {
		st := ServiceStatus{Model: model, Environment: environment}
		r, err := em.client.Status(ctx, em.ufCode, int(model), em.env, nfe.StatusRequest(em.env, em.ufCode))
		switch {
		case err != nil:
			st.Message = sefazErrorText(err)
		default:
			st.Online, st.Message = r.Code == 107, r.String()
		}
		out.Body.Items = append(out.Body.Items, st)
	}
	return out, nil
}

// NewSefazConfig: os endereços e as autoridades certificadoras (caFile: um
// PEM com a cadeia da ICP-Brasil, somada às do sistema; vazio = só as do
// sistema).
func NewSefazConfig(baseURL, caFile string, readFile func(string) ([]byte, error)) (SefazConfig, error) {
	cfg := SefazConfig{BaseURL: baseURL}
	if caFile == "" {
		return cfg, nil
	}
	pem, err := readFile(caFile)
	if err != nil {
		return cfg, fmt.Errorf("SEFAZ_CA_FILE: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return cfg, errors.New("SEFAZ_CA_FILE: no certificate found in the file")
	}
	cfg.RootCAs = pool
	return cfg, nil
}
