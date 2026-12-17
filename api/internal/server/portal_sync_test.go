package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/inbox"
	"github.com/RicoGama/ceasa-fruit/api/internal/portalsync"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

// fakeVPS: o site na VPS, só a parte de troca de dados com o box.
type fakeVPS struct {
	mu        sync.Mutex
	accounts  []portalsync.Account
	customers map[string]portalsync.Customer
	deleted   []string
	pushes    int // quantos PUT de cliente chegaram
	inbox     portalsync.Inbox
	acks      []portalsync.Ack
	statuses  map[string]portalsync.QuoteStatus
	token     string
}

func (f *fakeVPS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == "PUT" && r.URL.Path == "/api/sync/accounts":
		var v struct {
			Accounts []portalsync.Account `json:"accounts"`
		}
		_ = json.Unmarshal(body, &v)
		f.accounts = v.Accounts
	case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/api/sync/customers/"):
		var c portalsync.Customer
		_ = json.Unmarshal(body, &c)
		f.customers[strings.TrimPrefix(r.URL.Path, "/api/sync/customers/")] = c
		f.pushes++
	case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/sync/customers/"):
		id := strings.TrimPrefix(r.URL.Path, "/api/sync/customers/")
		delete(f.customers, id)
		f.deleted = append(f.deleted, id)
	case r.Method == "GET" && r.URL.Path == "/api/sync/inbox":
		_ = json.NewEncoder(w).Encode(f.inbox)
		return
	case r.Method == "POST" && r.URL.Path == "/api/sync/inbox/ack":
		var a portalsync.Ack
		_ = json.Unmarshal(body, &a)
		f.acks = append(f.acks, a)
		f.inbox = portalsync.Inbox{}
	case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/api/sync/quotes/"):
		var st portalsync.QuoteStatus
		_ = json.Unmarshal(body, &st)
		f.statuses[strings.TrimPrefix(r.URL.Path, "/api/sync/quotes/")] = st
	default:
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func TestIntegrationPortalSync(t *testing.T) {
	env := setupIntegrationEnv(t, func(d *Deps) { d.PortalURL = "https://site.test/area" })
	resetDatabase(t, env.pool)
	ctx := context.Background()
	if _, err := env.pool.Exec(ctx, "TRUNCATE price_tables CASCADE; TRUNCATE portal_sync_customers; UPDATE portal_sync SET accounts_hash = NULL"); err != nil {
		t.Fatal(err)
	}
	createAdmin(t, env.pool, "admin@test.com", "admin-password")
	admin := newClient(t, env.srv.URL)
	admin.expect(http.StatusOK, "POST", "/auth/login", map[string]any{"email": "admin@test.com", "password": "admin-password"}, nil)

	var tomato, table, cust, store idResp
	admin.expect(http.StatusCreated, "POST", "/products", map[string]any{"name": "Tomate", "category": "vegetable", "stockUnit": "box"}, &tomato)
	admin.expect(http.StatusOK, "PUT", "/prices/daily", map[string]any{"date": day(0), "prices": []map[string]any{
		{"productId": tomato.ID, "unitKind": "stock", "price": "100.00"},
	}}, nil)
	admin.expect(http.StatusCreated, "POST", "/price-tables", map[string]any{"name": "Menos 10", "adjustmentPercent": "-10"}, &table)
	admin.expect(http.StatusCreated, "POST", "/customers", map[string]any{"personType": "company", "legalName": "Rede Bom Preço", "priceTableId": table.ID, "phone": "(21) 99876-5432"}, &cust)
	var stores struct {
		Items []idResp `json:"items"`
	}
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/customers/%d/stores", cust.ID), map[string]any{"code": "63", "name": "Vicente"}, &stores)
	store = stores.Items[0]

	// O convite leva para a área do cliente no site.
	var acc idResp
	admin.expect(http.StatusCreated, "POST", fmt.Sprintf("/customers/%d/portal-accounts", cust.ID), map[string]any{"name": "Comprador", "email": "compras@rede.com"}, &acc)
	msg := env.mailer.waitFor(t, "compras@rede.com", "Seu acesso à área do cliente")
	m := regexp.MustCompile(`https://site\.test/area/criar-senha\?token=([A-Za-z0-9]+)`).FindStringSubmatch(msg.Text)
	if m == nil {
		t.Fatalf("invite link: %s", msg.Text)
	}
	sum := sha256.Sum256([]byte(m[1]))

	vps := &fakeVPS{customers: map[string]portalsync.Customer{}, statuses: map[string]portalsync.QuoteStatus{}, token: "segredo"}
	srv := httptest.NewServer(vps)
	t.Cleanup(srv.Close)
	syncer := &portalsync.Syncer{DB: postgres.NewDB(env.pool), URL: srv.URL, Token: "segredo", Emails: env.queue,
		PortalURL: "https://site.test/area", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	sync := func() {
		t.Helper()
		if err := syncer.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// --- Contas e dados do cliente ------------------------------------------------------
	sync()
	key := fmt.Sprint(cust.ID)
	if len(vps.accounts) != 1 || vps.accounts[0].Email != "compras@rede.com" || !vps.accounts[0].Active ||
		len(vps.accounts[0].Tokens) != 1 || vps.accounts[0].Tokens[0].Hash != hex.EncodeToString(sum[:]) {
		t.Fatalf("accounts: %+v", vps.accounts)
	}
	c, ok := vps.customers[key]
	if !ok || len(c.Stores) != 1 || c.Stores[0].Name != "Vicente" || len(c.Products) != 1 ||
		c.Products[0].Prices[0].Price == nil || c.Products[0].Prices[0].Price.String() != "90.00" {
		t.Fatalf("customer: %+v", c)
	}
	sync() // nada mudou: não reenvia
	if vps.pushes != 1 {
		t.Fatalf("pushes: %d", vps.pushes)
	}

	// --- Cotação: entra uma vez só, mesmo se o aviso se perder --------------------------------
	quote := portalsync.Quote{ID: "Q-1", AccountID: acc.ID, CustomerID: cust.ID, StoreID: store.ID, DeliveryMode: "delivery", DesiredDate: day(1),
		Items: []portalsync.QuoteItem{{ProductID: tomato.ID, Line: "conventional", UnitKind: "stock", Quantity: quantity.MustParse("3")}}}
	vps.inbox = portalsync.Inbox{Quotes: []portalsync.Quote{quote}}
	sync()
	vps.inbox = portalsync.Inbox{Quotes: []portalsync.Quote{quote}} // a VPS manda de novo
	sync()
	var orders []webOrderResp
	var list struct {
		Items []webOrderResp `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/web-orders", nil, &list)
	orders = list.Items
	if len(orders) != 1 || len(vps.acks) != 2 || vps.acks[1].Quotes[0].BoxOrderID != orders[0].ID {
		t.Fatalf("intake: %+v acks %+v", orders, vps.acks)
	}
	var wo struct {
		webOrderResp
		Store *struct {
			Name string `json:"name"`
		} `json:"store"`
		Version int32 `json:"version"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/web-orders/%d", orders[0].ID), nil, &wo)
	if wo.Store == nil || wo.Store.Name != "Vicente" || *wo.Items[0].QuotedPrice != "90.00" {
		t.Fatalf("web order: %+v", wo)
	}

	// --- A resposta volta para a VPS, e o e-mail aponta para o site -------------------------
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/web-orders/%d/reject", wo.ID), map[string]any{"reason": "Sem tomate hoje"}, nil)
	sync()
	if st := vps.statuses["Q-1"]; st.Status != "rejected" || st.RejectReason == nil || *st.RejectReason != "Sem tomate hoje" || st.BoxOrderID != wo.ID {
		t.Fatalf("status: %+v", vps.statuses)
	}
	rej := env.mailer.waitFor(t, "compras@rede.com", "não confirmad")
	if !strings.Contains(rej.Text, "https://site.test/area/cotacoes/Q-1") {
		t.Fatalf("rejection email link: %s", rej.Text)
	}
	delete(vps.statuses, "Q-1")
	sync() // já enviada: não repete
	if _, again := vps.statuses["Q-1"]; again {
		t.Fatal("status pushed twice")
	}

	// --- Produto que saiu do catálogo: recusada na entrada, com o motivo --------------------
	vps.inbox = portalsync.Inbox{Quotes: []portalsync.Quote{{ID: "Q-2", AccountID: acc.ID, CustomerID: cust.ID, DeliveryMode: "pickup", DesiredDate: day(0),
		Items: []portalsync.QuoteItem{{ProductID: 999999, Line: "conventional", UnitKind: "stock", Quantity: quantity.MustParse("1")}}}}}
	sync()
	if st := vps.statuses["Q-2"]; st.Status != "rejected" || st.RejectReason == nil {
		t.Fatalf("intake rejection: %+v", vps.statuses)
	}
	admin.expect(http.StatusOK, "GET", "/web-orders", nil, &list)
	if len(list.Items) != 1 {
		t.Fatalf("rejected quote became an order: %+v", list.Items)
	}

	// --- Esqueci a senha (pedido feito no site): o e-mail sai do box, com link do site --------
	vps.inbox = portalsync.Inbox{Resets: []portalsync.Reset{{ID: "R-1", Email: "Compras@Rede.com"}}}
	sync()
	reset := env.mailer.waitFor(t, "compras@rede.com", "Troca de senha")
	if !strings.Contains(reset.Text, "https://site.test/area/criar-senha?token=") || len(vps.accounts[0].Tokens) != 2 {
		t.Fatalf("reset: %s / %+v", reset.Text, vps.accounts)
	}

	// --- Formulário público "Minha cotação" (sem login): cai na caixa de entrada ------------
	lead := inbox.SiteLead{
		ID: "7", Company: "Rede Bom Preço", Name: "Ana", Phone: "21 998765432", Email: "ana@nova.test",
		Frequency: "Semanal", Notes: "Entrega até 6h.", CreatedAt: time.Now(),
		Items: []inbox.SiteLeadItem{{ProductID: tomato.ID, Name: "Tomate", Quantity: 3, Unit: "box"}, {ProductID: tomato.ID, Name: "Tomate", Select: true, Quantity: 1, Unit: "kg"}},
	}
	other := inbox.SiteLead{ID: "8", Company: "Mercadinho Novo", Name: "Beto", Email: "beto@novo.test", Notes: "Quero conhecer o portfólio."}
	vps.inbox = portalsync.Inbox{Leads: []inbox.SiteLead{lead, other}}
	sync()
	if a := vps.acks[len(vps.acks)-1]; len(a.Leads) != 2 {
		t.Fatalf("leads ack: %+v", a)
	}
	vps.inbox = portalsync.Inbox{Leads: []inbox.SiteLead{lead}} // a VPS manda de novo (ack perdido)
	sync()
	var box struct {
		Items []struct {
			ID         int64  `json:"id"`
			Source     string `json:"source"`
			Subject    string `json:"subject"`
			WebOrderID *int64 `json:"webOrderId"`
			Customer   *struct {
				ID int64 `json:"id"`
			} `json:"customer"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", "/inbox?source=site&search=Cota%C3%A7%C3%A3o", nil, &box)
	if len(box.Items) != 2 {
		t.Fatalf("site leads in inbox: %+v", box.Items)
	}
	byName := map[string]int{}
	for i, it := range box.Items {
		byName[it.Subject] = i
	}
	first := box.Items[byName["Cotação do site nº 7 · Rede Bom Preço"]]
	if first.WebOrderID != nil || first.Customer == nil || first.Customer.ID != cust.ID {
		t.Fatalf("lead matched by phone: %+v", first)
	}
	if b := box.Items[byName["Cotação do site nº 8 · Mercadinho Novo"]]; b.Customer != nil {
		t.Fatalf("unknown sender got a customer: %+v", b)
	}
	var detail struct {
		Body    string `json:"body"`
		Version int32  `json:"version"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/inbox/%d", first.ID), nil, &detail)
	for _, want := range []string{"Contato: Ana", "- 3 caixas de Tomate", "- 1 quilo de Tomate · Faisão Select", "Entrega até 6h."} {
		if !strings.Contains(detail.Body, want) {
			t.Fatalf("lead body without %q:\n%s", want, detail.Body)
		}
	}
	// É um pedido como os outros: dá para pegar e descartar.
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/claim", first.ID), map[string]any{"version": detail.Version}, &detail)
	admin.expect(http.StatusOK, "POST", fmt.Sprintf("/inbox/%d/discard", first.ID), map[string]any{"version": detail.Version, "reason": "Só cotação"}, nil)

	// --- Conta desativada: a VPS tira o acesso e os dados do cliente ------------------------
	var accs struct {
		Items []struct {
			ID      int64 `json:"id"`
			Version int32 `json:"version"`
		} `json:"items"`
	}
	admin.expect(http.StatusOK, "GET", fmt.Sprintf("/customers/%d/portal-accounts", cust.ID), nil, &accs)
	admin.expect(http.StatusOK, "PUT", fmt.Sprintf("/portal-accounts/%d", acc.ID), map[string]any{"name": "Comprador", "email": "compras@rede.com", "active": false, "version": accs.Items[0].Version}, nil)
	sync()
	if vps.accounts[0].Active || len(vps.deleted) != 1 || vps.deleted[0] != key {
		t.Fatalf("deactivated: %+v deleted %v", vps.accounts, vps.deleted)
	}
}
