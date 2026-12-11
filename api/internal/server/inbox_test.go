package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/backend/memory"
	imapserver "github.com/emersion/go-imap/server"

	"github.com/RicoGama/ceasa-fruit/api/internal/config"
	"github.com/RicoGama/ceasa-fruit/api/internal/inbox"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

type inboxResp struct {
	ID       int64  `json:"id"`
	Source   string `json:"source"`
	Status   string `json:"status"`
	Customer *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"customer"`
	SenderName    *string `json:"senderName"`
	SenderEmail   *string `json:"senderEmail"`
	ForwardedBy   *string `json:"forwardedBy"`
	Subject       *string `json:"subject"`
	Body          *string `json:"body"`
	WebOrderID    *int64  `json:"webOrderId"`
	SaleID        *int64  `json:"saleId"`
	SaleNumber    *int64  `json:"saleNumber"`
	AssignedName  *string `json:"assignedName"`
	DiscardReason *string `json:"discardReason"`
	Attachments   []struct {
		ID          int64  `json:"id"`
		Filename    string `json:"filename"`
		ContentType string `json:"contentType"`
		Size        int32  `json:"size"`
	} `json:"attachments"`
	Timeline []struct {
		Kind string  `json:"kind"`
		Note *string `json:"note"`
		User *string `json:"user"`
	} `json:"timeline"`
	Version int32 `json:"version"`
}

func (o inboxResp) kinds() string {
	k := make([]string, 0, len(o.Timeline))
	for _, e := range o.Timeline {
		k = append(k, e.Kind)
	}
	return strings.Join(k, ",")
}

// fakeIMAP: um servidor IMAP de verdade (em memória), com a pasta "Pedidos".
func fakeIMAP(t *testing.T) (addr string, add func(raw string)) {
	t.Helper()
	be := memory.New()
	u, err := be.Login(nil, "username", "password")
	if err != nil {
		t.Fatal(err)
	}
	if err := u.CreateMailbox("Pedidos"); err != nil {
		t.Fatal(err)
	}
	mbox, err := u.GetMailbox("Pedidos")
	if err != nil {
		t.Fatal(err)
	}
	s := imapserver.New(be)
	s.AllowInsecureAuth = true
	s.ErrorLog = discardLog{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.Serve(ln) }()
	t.Cleanup(func() { _ = s.Close() })
	return ln.Addr().String(), func(raw string) {
		raw = strings.ReplaceAll(raw, "\n", "\r\n")
		if err := mbox.CreateMessage(nil, time.Now(), bytes.NewBufferString(raw)); err != nil {
			t.Fatal(err)
		}
	}
}

type discardLog struct{}

func (discardLog) Printf(string, ...any) {}
func (discardLog) Println(...any)        {}

// Caixa de entrada de pedidos: e-mail do pedidos@ (IMAP), lançamento manual
// com foto, pedido do site; pegar, anotar, descartar, reabrir; virar venda e
// acompanhar a venda na linha do tempo.
func TestIntegrationInbox(t *testing.T) {
	addr, addMail := fakeIMAP(t)
	host, port, _ := net.SplitHostPort(addr)
	var portN int
	fmt.Sscan(port, &portN)
	var poller *inbox.MailPoller
	env := setupIntegrationEnv(t, func(d *Deps) {
		poller = &inbox.MailPoller{
			DB: postgres.NewDB(d.Pool), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			Config: config.OrdersMail{Address: "pedidos@faisao.test", Host: host, Port: portN, Username: "username",
				Password: "password", TLS: "none", Mailbox: "Pedidos", SinceDays: 1},
		}
		d.InboxMail = poller
	})
	resetDatabase(t, env.pool)
	if _, err := env.pool.Exec(context.Background(),
		"UPDATE inbox_mail_state SET mailbox = NULL, uid_validity = NULL, last_uid = 0, last_checked_at = NULL, last_success_at = NULL, last_error = NULL, imported = 0"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var cust, prod idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Mercado Bom Preço Ltda",
		"tradeName": "Bom Preço", "email": "Compras@BomPreco.test"}, &cust)
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Abacate", "category": "fruit", "stockUnit": "box"}, &prod)

	// --- E-mail ---------------------------------------------------------------------------
	addMail(`From: "Compras Bom Preço" <compras@bompreco.test>
To: pedidos@faisao.test
Subject: =?UTF-8?Q?Pedido_para_ter=C3=A7a?=
Message-ID: <p1@bompreco.test>
Date: Tue, 08 Dec 2026 07:10:00 -0300
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="XX"

--XX
Content-Type: text/plain; charset=utf-8

Bom dia, segue o pedido:
10 cx abacate
--XX
Content-Type: application/pdf; name="pedido.pdf"
Content-Disposition: attachment; filename="pedido.pdf"
Content-Transfer-Encoding: base64

JVBERi0xLjQKJcOkw7zDtsOfCg==
--XX--
`)
	addMail(`From: Admin <admin@test.com>
To: pedidos@faisao.test
Subject: Fwd: pedido
Message-ID: <p2@test.com>
Content-Type: text/plain; charset=utf-8

---------- Forwarded message ---------
De: Quitanda da Praça <quitanda@praca.test>
Date: seg., 7 de dez.
Subject: pedido

5 cx de manga
`)
	addMail(`From: alguem@desconhecido.test
Subject: cotação
Message-ID: <p3@desconhecido.test>
Content-Type: text/html; charset=iso-8859-1

<html><head><style>p{color:red}</style></head><body><p>Quero 3 cx de lim&atilde;o</p><p>Obrigado</p></body></html>
`)

	type checkR struct {
		Imported int `json:"imported"`
		Mail     struct {
			Configured bool    `json:"configured"`
			Address    string  `json:"address"`
			LastError  *string `json:"lastError"`
		} `json:"mail"`
	}
	var chk checkR
	admin.expect(http.StatusOK, "POST", "/inbox/mail/check", nil, &chk)
	if chk.Imported != 3 || !chk.Mail.Configured || chk.Mail.LastError != nil || chk.Mail.Address != "pedidos@faisao.test" {
		t.Fatalf("check: %+v", chk)
	}
	// De novo: nada novo (a posição avançou).
	admin.expect(http.StatusOK, "POST", "/inbox/mail/check", nil, &chk)
	if chk.Imported != 0 {
		t.Fatalf("second check imported %d", chk.Imported)
	}
	// O servidor "renumerou" a caixa: lê de novo, mas o Message-ID não deixa repetir.
	if _, err := env.pool.Exec(context.Background(), "UPDATE inbox_mail_state SET uid_validity = 999"); err != nil {
		t.Fatal(err)
	}
	admin.expect(http.StatusOK, "POST", "/inbox/mail/check", nil, &chk)
	if chk.Imported != 0 {
		t.Fatalf("re-read after UIDVALIDITY change imported %d", chk.Imported)
	}

	var list struct {
		Items []inboxResp `json:"items"`
		Total int64       `json:"total"`
	}
	admin.expect(http.StatusOK, "GET", "/inbox?status=open", nil, &list)
	if list.Total != 3 {
		t.Fatalf("open: %d %+v", list.Total, list.Items)
	}
	bySubject := map[string]inboxResp{}
	for _, it := range list.Items {
		var full inboxResp
		admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", it.ID), nil, &full)
		bySubject[deref(full.Subject)] = full
	}
	p1 := bySubject["Pedido para terça"]
	if p1.Customer == nil || p1.Customer.ID != cust.ID || p1.Status != "new" || deref(p1.SenderEmail) != "compras@bompreco.test" ||
		!strings.Contains(deref(p1.Body), "10 cx abacate") || len(p1.Attachments) != 1 || p1.Attachments[0].ContentType != "application/pdf" ||
		p1.kinds() != "received" {
		t.Fatalf("e-mail do cliente: %+v", p1)
	}
	st, pdf := admin.raw("GET", fmt.Sprintf("/inbox/%d/attachments/%d", p1.ID, p1.Attachments[0].ID), nil)
	if st != http.StatusOK || !strings.HasPrefix(pdf, "%PDF-1.4") {
		t.Fatalf("attachment: %d %q", st, pdf)
	}
	p2 := bySubject["Fwd: pedido"]
	if deref(p2.SenderEmail) != "quitanda@praca.test" || deref(p2.SenderName) != "Quitanda da Praça" ||
		!strings.Contains(deref(p2.ForwardedBy), "admin@test.com") || p2.Customer != nil {
		t.Fatalf("encaminhado: %+v", p2)
	}
	p3 := bySubject["cotação"]
	if deref(p3.Body) != "Quero 3 cx de limão\nObrigado" {
		t.Fatalf("html: %q", deref(p3.Body))
	}

	var counters struct {
		New  int `json:"new"`
		Mine int `json:"mine"`
	}
	admin.expect(http.StatusOK, "GET", "/inbox/counters", nil, &counters)
	if counters.New != 3 || counters.Mine != 0 {
		t.Fatalf("counters: %+v", counters)
	}

	// --- Pegar, soltar, cliente, anotação, versão velha ------------------------------------
	var o inboxResp
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/claim", p2.ID), map[string]any{"version": p2.Version}, &o)
	if o.Status != "in_progress" || deref(o.AssignedName) == "" {
		t.Fatalf("claimed: %+v", o)
	}
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/inbox/%d/claim", p2.ID), map[string]any{"version": p2.Version}, nil)
	admin.expect(http.StatusOK, "GET", "/inbox/counters", nil, &counters)
	if counters.New != 2 || counters.Mine != 1 {
		t.Fatalf("counters after claim: %+v", counters)
	}
	var quitanda idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Quitanda da Praça"}, &quitanda)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/customer", p2.ID), map[string]any{"customerId": quitanda.ID, "version": o.Version}, &o)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/notes", p2.ID), map[string]any{"note": "Liguei, confirma 5 cx", "version": o.Version}, &o)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/release", p2.ID), map[string]any{"version": o.Version}, &o)
	if o.Status != "new" || o.Customer == nil || o.Customer.ID != quitanda.ID || o.kinds() != "received,claimed,customer,note,released" {
		t.Fatalf("after actions: %s %+v", o.kinds(), o)
	}

	// --- Descartar e reabrir ----------------------------------------------------------------
	admin.expect(http.StatusUnprocessableEntity, "POST", fmt.Sprintf("/inbox/%d/discard", p3.ID), map[string]any{"reason": " ", "version": p3.Version}, nil)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/discard", p3.ID), map[string]any{"reason": "Só cotação", "version": p3.Version}, &o)
	if o.Status != "discarded" || deref(o.DiscardReason) != "Só cotação" {
		t.Fatalf("discarded: %+v", o)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/reopen", p3.ID), map[string]any{"version": o.Version}, &o)
	if o.Status != "new" || o.DiscardReason != nil {
		t.Fatalf("reopened: %+v", o)
	}

	// --- Lançamento manual: telefone com a foto do papel ----------------------------------------
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("source", "phone")
	_ = w.WriteField("customerId", fmt.Sprint(cust.ID))
	_ = w.WriteField("body", "Ligou pedindo 2 cx de abacate")
	_ = w.WriteField("senderName", "Seu Zé")
	fw, _ := w.CreateFormFile("files", "papel.jpg")
	_, _ = fw.Write([]byte("\xff\xd8\xff\xe0 foto"))
	_ = w.Close()
	req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/inbox", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := admin.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("manual: %d %s", resp.StatusCode, body)
	}
	var manual inboxResp
	if err := json.Unmarshal(body, &manual); err != nil {
		t.Fatal(err)
	}
	if manual.Source != "phone" || manual.Status != "in_progress" || len(manual.Attachments) != 1 ||
		deref(manual.Body) != "Ligou pedindo 2 cx de abacate" || deref(manual.SenderName) != "Seu Zé" ||
		manual.Attachments[0].ContentType != "image/jpeg" || manual.Customer == nil {
		t.Fatalf("manual: %+v", manual)
	}

	// --- Virar venda ------------------------------------------------------------------------------
	saleBody := func(inboxID int64) map[string]any {
		return map[string]any{"customerId": cust.ID, "channel": "phone", "deliveryMode": "pickup", "inboxOrderId": inboxID,
			"items": []map[string]any{{"productId": prod.ID, "unitKind": "stock", "quantity": "2", "unitPrice": "50.00"}}}
	}
	var sale struct {
		ID      int64 `json:"id"`
		Number  int64 `json:"number"`
		Version int32 `json:"version"`
	}
	admin.expect(http.StatusCreated, "POST", "/sales", saleBody(manual.ID), &sale)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", manual.ID), nil, &o)
	if o.Status != "converted" || o.SaleID == nil || *o.SaleID != sale.ID || o.SaleNumber == nil || *o.SaleNumber != sale.Number {
		t.Fatalf("converted: %+v", o)
	}
	var saleDetail struct {
		InboxOrderID *int64 `json:"inboxOrderId"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/sales/%d", sale.ID), nil, &saleDetail)
	if saleDetail.InboxOrderID == nil || *saleDetail.InboxOrderID != manual.ID {
		t.Fatalf("sale does not point back to the inbox order: %+v", saleDetail)
	}
	// O mesmo pedido não vira duas vendas (e nada é gravado).
	before := countRows(t, env, "SELECT count(*) FROM sales")
	if st, out := admin.raw("POST", "/sales", saleBody(manual.ID)); st != http.StatusConflict {
		t.Fatalf("second sale: %d %s", st, out)
	}
	if countRows(t, env, "SELECT count(*) FROM sales") != before {
		t.Fatal("second sale was saved")
	}
	// Convertido não se descarta.
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/inbox/%d/discard", manual.ID), map[string]any{"reason": "x", "version": o.Version}, nil)

	// A venda segue: entregue, e depois outra venda cancelada permite reabrir o pedido.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", sale.ID), map[string]any{"action": "deliver", "version": sale.Version}, nil)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", manual.ID), nil, &o)
	if !strings.HasSuffix(o.kinds(), "converted,sale_delivered") {
		t.Fatalf("timeline after delivery: %s", o.kinds())
	}
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/inbox/%d/reopen", manual.ID), map[string]any{"version": o.Version}, nil)

	var sale2 struct {
		ID      int64 `json:"id"`
		Version int32 `json:"version"`
	}
	admin.expect(http.StatusCreated, "POST", "/sales", saleBody(p1.ID), &sale2)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/sales/%d/status", sale2.ID), map[string]any{"action": "cancel", "reason": "Cliente desistiu", "version": sale2.Version}, nil)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", p1.ID), nil, &o)
	if o.Status != "converted" || !strings.HasSuffix(o.kinds(), "converted,sale_cancelled") {
		t.Fatalf("cancelled sale: %s %+v", o.kinds(), o)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/reopen", p1.ID), map[string]any{"version": o.Version}, &o)
	if o.Status != "new" || o.SaleID != nil {
		t.Fatalf("reopened after cancelled sale: %+v", o)
	}

	// --- Pedido do site: aparece sozinho e acompanha a decisão -------------------------------------
	var webID int64
	if err := env.pool.QueryRow(context.Background(),
		"INSERT INTO web_orders (customer_id, delivery_mode, desired_date, notes) VALUES ($1, 'pickup', current_date, 'Pelo site') RETURNING id",
		cust.ID).Scan(&webID); err != nil {
		t.Fatal(err)
	}
	admin.expect(http.StatusOK, "GET", "/inbox?source=site", nil, &list)
	if list.Total != 1 || list.Items[0].WebOrderID == nil || *list.Items[0].WebOrderID != webID || list.Items[0].Status != "new" {
		t.Fatalf("site order: %+v", list)
	}
	site := list.Items[0]
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/inbox/%d/discard", site.ID), map[string]any{"reason": "x", "version": site.Version}, nil)
	if st, out := admin.raw("POST", "/sales", saleBody(site.ID)); st != http.StatusUnprocessableEntity || !strings.Contains(out, "webOrderId") {
		t.Fatalf("site via inbox: %d %s", st, out)
	}
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/web-orders/%d/reject", webID), map[string]any{"reason": "Sem abacate"}, nil)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", site.ID), nil, &o)
	if o.Status != "discarded" || deref(o.DiscardReason) != "Recusado: Sem abacate" || o.kinds() != "received,discarded" {
		t.Fatalf("site rejected: %s %+v", o.kinds(), o)
	}

	// --- E-mail que chega depois ---------------------------------------------------------------------
	addMail(`From: compras@bompreco.test
Subject: Mais um
Message-ID: <p4@bompreco.test>
Content-Type: text/plain

2 cx de abacate
`)
	admin.expect(http.StatusOK, "POST", "/inbox/mail/check", nil, &chk)
	if chk.Imported != 1 {
		t.Fatalf("new mail: %+v", chk)
	}
	admin.expect(http.StatusOK, "GET", "/inbox?search=bom%20preco&status=open", nil, &list)
	if list.Total < 1 {
		t.Fatalf("search: %+v", list)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
