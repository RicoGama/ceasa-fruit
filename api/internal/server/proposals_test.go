package server

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/inbox"
	"github.com/RicoGama/ceasa-fruit/api/internal/portalsync"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// Proposta de preços para quem pediu pelo site sem ser cliente: versões,
// e-mail, aceite → venda; e a perdida, com motivo, no painel do gestor.
func TestIntegrationProposals(t *testing.T) {
	env := setupIntegrationEnv(t)
	resetDatabase(t, env.pool)
	ctx := t.Context()
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var tomato idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Tomate", "category": "vegetable", "stockUnit": "box"}, &tomato)
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{
		{"productId": tomato.ID, "unitKind": "stock", "price": "100.00"},
	}}, nil)

	// Dois pedidos pelo formulário do site, de quem não é cliente.
	vps := &fakeVPS{customers: map[string]portalsync.Customer{}, statuses: map[string]portalsync.QuoteStatus{}, token: "segredo"}
	srv := httptest.NewServer(vps)
	t.Cleanup(srv.Close)
	syncer := &portalsync.Syncer{DB: postgres.NewDB(env.pool), URL: srv.URL, Token: "segredo", Emails: env.queue,
		PortalURL: "https://site.test/area", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	vps.inbox = portalsync.Inbox{Leads: []inbox.SiteLead{
		{ID: "1", Company: "Mercado Novo", Name: "Ana", Email: "ana@novo.test", Phone: "21 99999-0000", City: "Niterói / RJ", CreatedAt: time.Now(),
			Items: []inbox.SiteLeadItem{{ProductID: tomato.ID, Name: "Tomate", Quantity: 3, Unit: "box"}}},
		{ID: "2", Company: "Quitanda X", Name: "Beto", Email: "beto@x.test", CreatedAt: time.Now(),
			Items: []inbox.SiteLeadItem{{ProductID: tomato.ID, Name: "Tomate", Quantity: 1, Unit: "box"}}},
	}}
	if err := syncer.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []struct {
			ID      int64  `json:"id"`
			Subject string `json:"subject"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/inbox?source=site", nil, &list)
	ids := map[string]int64{}
	for _, it := range list.Items {
		ids[strings.SplitN(it.Subject, " · ", 2)[1]] = it.ID
	}
	ana, beto := ids["Mercado Novo"], ids["Quitanda X"]
	var order struct {
		Status    string `json:"status"`
		Requester *struct{ Company, Name, Email, Phone, City string }
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", ana), nil, &order)
	if order.Requester == nil || order.Requester.Company != "Mercado Novo" || order.Requester.City != "Niterói / RJ" {
		t.Fatalf("requester: %+v", order.Requester)
	}

	// Rascunho: o mix pedido, com o preço do dia sugerido.
	type item struct {
		ProductID int64   `json:"productId"`
		UnitKind  string  `json:"unitKind"`
		Quantity  string  `json:"quantity"`
		UnitPrice *string `json:"unitPrice"`
	}
	var draft struct {
		From           string  `json:"from"`
		Items          []item  `json:"items"`
		RecipientEmail *string `json:"recipientEmail"`
		ValidUntil     string  `json:"validUntil"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d/proposal-draft", ana), nil, &draft)
	if draft.From != "requested" || len(draft.Items) != 1 || draft.Items[0].Quantity != "3" || draft.Items[0].UnitPrice == nil || *draft.Items[0].UnitPrice != "100.00" ||
		draft.RecipientEmail == nil || *draft.RecipientEmail != "ana@novo.test" || draft.ValidUntil != day(1) {
		t.Fatalf("draft: %+v", draft)
	}

	type prop struct {
		ID      int64  `json:"id"`
		Version int32  `json:"version"`
		Status  string `json:"status"`
		Total   string `json:"total"`
		Text    string `json:"text"`
	}
	send := func(id int64, price string, want int, out any) {
		t.Helper()
		admin.expect(want, "POST", fmt.Sprintf("/inbox/%d/proposals", id), map[string]any{
			"items":      []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "3", "unitPrice": price}},
			"validUntil": day(1), "deliveryMode": "delivery", "freight": "20.00", "recipientName": "Ana", "email": "ana@novo.test",
		}, out)
	}
	var p1, p2 prop
	send(ana, "100.00", http.StatusCreated, &p1)
	if p1.Version != 1 || p1.Status != "sent" || p1.Total != "320.00" || !strings.Contains(p1.Text, "Total: R$ 320,00") {
		t.Fatalf("v1: %+v", p1)
	}
	msg := env.mailer.waitFor(t, "ana@novo.test", "Proposta")
	if !strings.Contains(msg.Text, "R$ 300,00") || !strings.Contains(msg.Text, "Frete: R$ 20,00") {
		t.Fatalf("email: %s", msg.Text)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", ana), nil, &order)
	if order.Status != "in_progress" {
		t.Fatalf("who answers takes the order: %s", order.Status)
	}

	// Cliente pediu desconto: versão 2; a 1 fica guardada como substituída.
	send(ana, "95.00", http.StatusCreated, &p2)
	var props struct{ Items []prop }
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d/proposals", ana), nil, &props)
	if len(props.Items) != 2 || props.Items[0].Version != 2 || props.Items[0].Status != "sent" || props.Items[1].Status != "superseded" {
		t.Fatalf("versions: %+v", props.Items)
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d/proposal-draft", ana), nil, &draft)
	if draft.From != "previous" || *draft.Items[0].UnitPrice != "95.00" {
		t.Fatalf("revise from previous: %+v", draft)
	}
	admin.expect(http.StatusConflict, "POST", fmt.Sprintf("/proposals/%d/accept", p1.ID), map[string]any{}, nil) // só a última
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/proposals/%d/accept", p2.ID), map[string]any{"note": "Confirmou por telefone"}, nil)
	send(ana, "90.00", http.StatusConflict, nil) // aceita: não manda outra por cima

	// Vira cliente e venda: o pedido fecha.
	var cust idResp
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Mercado Novo", "email": "ana@novo.test"}, &cust)
	admin.expect(http.StatusCreated, "POST", "/sales", map[string]any{"customerId": cust.ID, "channel": "website", "deliveryMode": "pickup", "inboxOrderId": ana,
		"items": []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "3", "unitPrice": "95.00"}}}, nil)
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", ana), nil, &order)
	if order.Status != "converted" {
		t.Fatalf("converted: %s", order.Status)
	}

	// O outro não fechou: perdida por preço; o pedido sai dos abertos.
	var pb prop
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/inbox/%d/proposals", beto), map[string]any{
		"items":      []map[string]any{{"productId": tomato.ID, "unitKind": "stock", "quantity": "1", "unitPrice": "100.00"}},
		"validUntil": day(1), "deliveryMode": "pickup",
	}, &pb)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/proposals/%d/lose", pb.ID), map[string]any{"reason": "price", "note": "Achou mais barato"}, nil)
	var bo struct {
		Status        string  `json:"status"`
		DiscardReason *string `json:"discardReason"`
		Timeline      []struct{ Kind string }
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", beto), nil, &bo)
	if bo.Status != "discarded" || bo.DiscardReason == nil || !strings.Contains(*bo.DiscardReason, "Preço") {
		t.Fatalf("lost: %+v", bo)
	}
	kinds := []string{}
	for _, e := range bo.Timeline {
		kinds = append(kinds, e.Kind)
	}
	if !strings.Contains(strings.Join(kinds, ","), "proposal_sent") || !strings.Contains(strings.Join(kinds, ","), "proposal_lost") {
		t.Fatalf("timeline: %v", kinds)
	}

	// Painel do gestor.
	var d struct {
		Proposals struct {
			Sent, Accepted, Lost int64
			AcceptedValue        string
			LossReasons          []struct {
				Reason string
				Count  int64
			}
		}
	}
	admin.expect(http.StatusOK, "GET", "/dashboard", nil, &d)
	if d.Proposals.Sent != 2 || d.Proposals.Accepted != 1 || d.Proposals.Lost != 1 || d.Proposals.AcceptedValue != "305.00" ||
		len(d.Proposals.LossReasons) != 1 || d.Proposals.LossReasons[0].Reason != "price" {
		t.Fatalf("dashboard: %+v", d.Proposals)
	}
}
