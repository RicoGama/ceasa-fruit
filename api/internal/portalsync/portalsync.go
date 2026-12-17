// Package portalsync liga o box à área do cliente no site (VPS).
//
// O box nunca recebe conexão de fora: é sempre ele que chama a VPS, com o
// mesmo segredo do catálogo (SITE_TOKEN).
//
//	box ── PUT  /api/sync/accounts          ──► contas (nome, e-mail, cliente, ativa) e o hash dos links de senha
//	box ── PUT  /api/sync/customers/{id}    ──► preços do dia do cliente, lojas, pedidos (90 dias) e o que falta pagar
//	box ── DELETE /api/sync/customers/{id}  ──► cliente sem conta ativa: some da VPS
//	box ── GET  /api/sync/inbox             ◄── cotações novas, cancelamentos e pedidos de "esqueci a senha"
//	box ── POST /api/sync/inbox/ack         ──► o que já entrou no box
//	box ── PUT  /api/sync/quotes/{id}       ──► a resposta da cotação (virou o pedido nº X, ou recusada)
//
// A senha do cliente fica só na VPS: o box manda o hash do link de criar a
// senha (o e-mail sai do box) e a VPS confere o link. Se a internet do box
// cair, a VPS segue com a última versão e as cotações esperam lá.
package portalsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/inbox"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/portal"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
	"github.com/RicoGama/ceasa-fruit/api/internal/signup"
	"github.com/RicoGama/ceasa-fruit/api/internal/weborder"
)

// Quanto tempo de pedidos vai para a VPS.
const purchasesWindow = 90 * 24 * time.Hour

// ---------------------------------------------------------------------------
// O que vai e vem
// ---------------------------------------------------------------------------

// Account: uma conta da área do cliente (sem senha: a senha fica na VPS).
type Account struct {
	ID         int64   `json:"id"`
	CustomerID int64   `json:"customerId"`
	Name       string  `json:"name"`
	Email      string  `json:"email"`
	Active     bool    `json:"active"`
	Tokens     []Token `json:"tokens"`
}

// Token: um link de criar ou trocar a senha ainda válido (só o hash SHA-256).
type Token struct {
	Hash      string    `json:"hash"`
	Kind      string    `json:"kind"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Address: endereço do cliente (Meus dados, só leitura na VPS).
type Address struct {
	PostalCode *string `json:"postalCode"`
	Street     *string `json:"street"`
	Number     *string `json:"number"`
	Complement *string `json:"complement"`
	District   *string `json:"district"`
	City       *string `json:"city"`
	State      *string `json:"state"`
}

// Customer: tudo o que a área do cliente mostra de um cliente.
type Customer struct {
	ID           int64                         `json:"id"`
	Name         string                        `json:"name"`
	TradeName    *string                       `json:"tradeName"`
	Document     *string                       `json:"document"`
	Email        *string                       `json:"email"`
	Phone        *string                       `json:"phone"`
	WhatsApp     *string                       `json:"whatsapp"`
	Address      Address                       `json:"address"`
	Company      string                        `json:"company"`
	Stores       []portal.PortalStore          `json:"stores"`
	Date         string                        `json:"date"`
	Products     []portal.PortalProduct        `json:"products"`
	Purchases    []portal.PortalPurchaseDetail `json:"purchases"`
	OpenTotal    money.Money                   `json:"openTotal"`
	OverdueTotal money.Money                   `json:"overdueTotal"`
	CashOnly     bool                          `json:"cashOnly" doc:"Overdue installments: new orders are paid in cash"`
	UpdatedAt    time.Time                     `json:"updatedAt"`
}

// Quote: uma cotação que o cliente mandou pela VPS.
type Quote struct {
	ID           string      `json:"id"`
	AccountID    int64       `json:"accountId"`
	CustomerID   int64       `json:"customerId"`
	StoreID      int64       `json:"storeId"`
	DeliveryMode string      `json:"deliveryMode"`
	DesiredDate  string      `json:"desiredDate"`
	Notes        *string     `json:"notes"`
	Items        []QuoteItem `json:"items"`
}

// QuoteItem: um item da cotação.
type QuoteItem struct {
	ProductID   int64             `json:"productId"`
	Line        string            `json:"line"`
	UnitKind    string            `json:"unitKind"`
	PackagingID *int64            `json:"packagingId"`
	Quantity    quantity.Quantity `json:"quantity"`
}

// Inbox: o que espera o box na VPS.
type Inbox struct {
	Quotes  []Quote  `json:"quotes"`
	Cancels []string `json:"cancels" doc:"Quotes the customer cancelled"`
	Resets  []Reset  `json:"resets" doc:"\"Forgot my password\" requests"`
	// Solicitações do formulário público "Minha cotação" (sem login).
	Leads []inbox.SiteLead `json:"leads"`
	// Pedidos de acesso à área do cliente (vão para a moderação).
	Signups []signup.SiteSignup `json:"signups"`
}

// Reset: um pedido de "esqueci a senha".
type Reset struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// Ack: o que já entrou no box (a VPS tira da caixa).
type Ack struct {
	Quotes  []QuoteAck `json:"quotes"`
	Cancels []string   `json:"cancels"`
	Resets  []string   `json:"resets"`
	Leads   []string   `json:"leads"`
	Signups []string   `json:"signups"`
}

// QuoteAck: a cotação entrou como o pedido do site boxOrderId.
type QuoteAck struct {
	ID         string `json:"id"`
	BoxOrderID int64  `json:"boxOrderId"`
}

// QuoteStatus: a resposta do box para a cotação.
type QuoteStatus struct {
	Status       string     `json:"status"`
	BoxOrderID   int64      `json:"boxOrderId,omitempty"`
	SaleID       *int64     `json:"saleId"`
	SaleNumber   *int64     `json:"saleNumber"`
	RejectReason *string    `json:"rejectReason"`
	DecidedAt    *time.Time `json:"decidedAt"`
}

// ---------------------------------------------------------------------------
// Syncer
// ---------------------------------------------------------------------------

// Syncer troca os dados com a VPS: quando algo muda e de tempos em tempos.
type Syncer struct {
	DB        postgres.DB
	URL       string // endereço do site
	Token     string // SITE_TOKEN
	Emails    auth.EmailQueue
	PortalURL string // a área do cliente no site (links dos e-mails)
	Logger    *slog.Logger
	Client    *http.Client
	// Interval: de quanto em quanto tempo busca as cotações (padrão 20 s).
	Interval time.Duration
	// Refresh: reenvia tudo mesmo sem mudança (padrão 30 min).
	Refresh time.Duration

	kickOnce sync.Once
	kick     chan struct{}
	mu       sync.Mutex
	lastFull time.Time
}

func (s *Syncer) kickCh() chan struct{} {
	s.kickOnce.Do(func() { s.kick = make(chan struct{}, 1) })
	return s.kick
}

// Notify recebe os avisos de mudança do banco e pede uma rodada quando muda
// algo que a área do cliente mostra.
func (s *Syncer) Notify(topic string) {
	switch topic {
	case "customers", "daily_prices", "price_tables", "products", "stock", "sales", "receivables", "web_orders", "resync":
		select {
		case s.kickCh() <- struct{}{}:
		default:
		}
	}
}

// Run troca os dados até o ctx acabar.
func (s *Syncer) Run(ctx context.Context) {
	if s.Interval <= 0 {
		s.Interval = 20 * time.Second
	}
	s.Logger.Info("portal: customer area on the site", "to", s.URL)
	retry := 5 * time.Second
	for {
		wait := s.Interval
		if err := s.SyncOnce(ctx); err != nil && ctx.Err() == nil {
			s.Logger.Warn("portal: sync failed", "error", err, "retry_in", retry)
			wait = min(retry, s.Interval)
			retry = min(retry*2, s.Interval)
		} else {
			retry = 5 * time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.kickCh():
			timer.Stop()
			select { // junta as mudanças seguidas numa rodada só
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			select {
			case <-s.kickCh():
			default:
			}
		}
	}
}

// SyncOnce faz uma rodada completa: busca o que chegou, envia as contas, os
// clientes que mudaram e as respostas das cotações.
func (s *Syncer) SyncOnce(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	refresh := s.Refresh
	if refresh <= 0 {
		refresh = 30 * time.Minute
	}
	force := time.Since(s.lastFull) > refresh
	err := s.round(ctx, force)
	_ = s.DB.InTx(ctx, func(tx postgres.Tx) error {
		if err != nil {
			msg := err.Error()
			return tx.SavePortalSyncError(ctx, &msg)
		}
		return tx.SavePortalSyncSuccess(ctx)
	})
	if err == nil && force {
		s.lastFull = time.Now()
	}
	return err
}

func (s *Syncer) round(ctx context.Context, force bool) error {
	if err := s.pullInbox(ctx); err != nil {
		return fmt.Errorf("inbox: %w", err)
	}
	if err := s.pushAccounts(ctx, force); err != nil {
		return fmt.Errorf("accounts: %w", err)
	}
	if err := s.pushCustomers(ctx, force); err != nil {
		return fmt.Errorf("customers: %w", err)
	}
	if err := s.pushStatuses(ctx); err != nil {
		return fmt.Errorf("quotes: %w", err)
	}
	return nil
}

// --- Caixa de entrada ------------------------------------------------------------------

func (s *Syncer) pullInbox(ctx context.Context) error {
	var in Inbox
	if err := s.call(ctx, http.MethodGet, "/api/sync/inbox", nil, &in); err != nil {
		return err
	}
	if len(in.Quotes)+len(in.Cancels)+len(in.Resets)+len(in.Leads)+len(in.Signups) == 0 {
		return nil
	}
	ack := Ack{Quotes: []QuoteAck{}, Cancels: []string{}, Resets: []string{}, Leads: []string{}, Signups: []string{}}
	// Pedidos de acesso: entram na moderação, já sabendo se o CPF/CNPJ é de
	// um cliente. Nada é liberado aqui.
	for _, su := range in.Signups {
		if err := s.DB.InTx(ctx, func(tx postgres.Tx) error {
			_, err := signup.Save(ctx, tx, su)
			return err
		}); err != nil {
			return err
		}
		ack.Signups = append(ack.Signups, su.ID)
	}
	// Formulário público: vira pedido na caixa de entrada (a mesma
	// solicitação não entra duas vezes, então buscar de novo não duplica).
	for _, l := range in.Leads {
		if err := s.DB.InTx(ctx, func(tx postgres.Tx) error {
			_, err := inbox.SaveSiteLead(ctx, tx, l)
			return err
		}); err != nil {
			return err
		}
		ack.Leads = append(ack.Leads, l.ID)
	}
	var rejected []struct {
		id     string
		reason string
	}
	for _, q := range in.Quotes {
		var orderID int64
		var reason string
		err := s.DB.InTx(ctx, func(tx postgres.Tx) error {
			id, why, err := intake(ctx, tx, q)
			orderID, reason = id, why
			return err
		})
		if err != nil && !errors.Is(err, errRollback) {
			return err
		}
		if orderID > 0 {
			ack.Quotes = append(ack.Quotes, QuoteAck{ID: q.ID, BoxOrderID: orderID})
		} else {
			rejected = append(rejected, struct {
				id     string
				reason string
			}{q.ID, reason})
		}
	}
	for _, id := range in.Cancels {
		if err := s.DB.InTx(ctx, func(tx postgres.Tx) error {
			o, err := tx.GetWebOrderByPortalQuote(ctx, &id)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // ainda não tinha entrado: a VPS já cancelou lá
			}
			if err != nil {
				return err
			}
			// Só cancela o que ainda espera; se o box já decidiu, a resposta
			// (que vai em seguida) prevalece.
			_, err = tx.CancelWebOrder(ctx, db.CancelWebOrderParams{ID: o.ID, CustomerID: o.CustomerID})
			return err
		}); err != nil {
			return err
		}
		ack.Cancels = append(ack.Cancels, id)
	}
	for _, r := range in.Resets {
		if err := s.DB.InTx(ctx, func(tx postgres.Tx) error {
			acc, err := tx.GetPortalAccountByEmail(ctx, auth.NormalizeEmail(r.Email))
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!acc.Active || !acc.CustomerActive)) {
				return nil // não diz a ninguém se o e-mail existe
			}
			if err != nil {
				return err
			}
			return portal.SendLink(ctx, tx, s.Emails, s.PortalURL, acc.ID, acc.Name, acc.Email, "reset")
		}); err != nil {
			s.Logger.Warn("portal: password reset email failed", "error", err)
		}
		ack.Resets = append(ack.Resets, r.ID)
	}
	// Recusadas na entrada (conta sem acesso, produto que saiu do catálogo):
	// a resposta tira a cotação da caixa (ela deixa de estar aguardando).
	for _, r := range rejected {
		reason := r.reason
		if err := s.call(ctx, http.MethodPut, "/api/sync/quotes/"+r.id, QuoteStatus{Status: "rejected", RejectReason: &reason}, nil); err != nil {
			return err
		}
	}
	return s.call(ctx, http.MethodPost, "/api/sync/inbox/ack", ack, nil)
}

// intake grava a cotação como pedido do site (uma vez só: a mesma cotação
// de novo devolve o pedido que já existe). Se não dá para aceitar (conta sem
// acesso, produto fora do catálogo), devolve o motivo para o cliente.
func intake(ctx context.Context, tx postgres.Tx, q Quote) (int64, string, error) {
	if o, err := tx.GetWebOrderByPortalQuote(ctx, &q.ID); err == nil {
		return o.ID, "", nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return 0, "", err
	}
	acc, err := tx.GetPortalAccount(ctx, q.AccountID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!acc.Active || acc.CustomerID != q.CustomerID)) {
		return 0, "Seu acesso à área do cliente foi desativado. Fale com o comercial.", nil
	}
	if err != nil {
		return 0, "", err
	}
	today := price.Today()
	desired, err := time.Parse(time.DateOnly, q.DesiredDate)
	if err != nil || desired.Before(today) {
		desired = today // o box ficou sem internet e a data passou
	}
	items := make([]weborder.WebOrderItemInput, 0, len(q.Items))
	for _, it := range q.Items {
		items = append(items, weborder.WebOrderItemInput{
			ProductID: it.ProductID, Line: it.Line, UnitKind: it.UnitKind, PackagingID: it.PackagingID, Quantity: it.Quantity,
		})
	}
	mode := q.DeliveryMode
	if mode != "delivery" {
		mode = "pickup"
	}
	notes := q.Notes
	if notes != nil && strings.TrimSpace(*notes) == "" {
		notes = nil
	}
	id, err := weborder.Create(ctx, tx, q.CustomerID, &q.AccountID, weborder.CreateFields{
		DeliveryMode: mode, DesiredDate: desired, Notes: notes, StoreID: q.StoreID, Items: items,
	})
	var he huma.StatusError
	if errors.As(err, &he) && he.GetStatus() == http.StatusUnprocessableEntity {
		return 0, "Algum produto da cotação não está mais disponível para cotar. Monte a cotação de novo pelo catálogo.", errRollback
	}
	if err != nil {
		return 0, "", err
	}
	if err := tx.SetWebOrderPortalQuote(ctx, db.SetWebOrderPortalQuoteParams{ID: id, PortalQuoteID: &q.ID}); err != nil {
		return 0, "", err
	}
	return id, "", nil
}

// errRollback desfaz o que a cotação recusada chegou a gravar; o motivo
// segue para o cliente.
var errRollback = errors.New("quote rejected at intake")

// --- Contas -----------------------------------------------------------------------------

func (s *Syncer) pushAccounts(ctx context.Context, force bool) error {
	var (
		accounts []Account
		last     *string
	)
	err := s.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		st, err := tx.GetPortalSync(ctx)
		if err != nil {
			return err
		}
		last = st.AccountsHash
		rows, err := tx.ListPortalSyncAccounts(ctx)
		if err != nil {
			return err
		}
		tokens, err := tx.ListPortalSyncTokens(ctx)
		if err != nil {
			return err
		}
		byAccount := map[int64][]Token{}
		for _, t := range tokens {
			byAccount[t.AccountID] = append(byAccount[t.AccountID], Token{Hash: hex.EncodeToString(t.TokenHash), Kind: t.Kind, ExpiresAt: t.ExpiresAt.UTC()})
		}
		accounts = make([]Account, 0, len(rows))
		for _, r := range rows {
			toks := byAccount[r.ID]
			if toks == nil {
				toks = []Token{}
			}
			accounts = append(accounts, Account{ID: r.ID, CustomerID: r.CustomerID, Name: r.Name, Email: r.Email, Active: r.Active, Tokens: toks})
		}
		return nil
	})
	if err != nil {
		return err
	}
	body := struct {
		Accounts []Account `json:"accounts"`
	}{accounts}
	hash := hashOf(body)
	if !force && last != nil && *last == hash {
		return nil
	}
	if err := s.call(ctx, http.MethodPut, "/api/sync/accounts", body, nil); err != nil {
		return err
	}
	return s.DB.InTx(ctx, func(tx postgres.Tx) error { return tx.SavePortalSyncAccounts(ctx, &hash) })
}

// --- Clientes ---------------------------------------------------------------------------

func (s *Syncer) pushCustomers(ctx context.Context, force bool) error {
	var ids []int64
	sent := map[int64]string{}
	err := s.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		if ids, err = tx.ListPortalSyncCustomers(ctx); err != nil {
			return err
		}
		rows, err := tx.ListPortalSyncHashes(ctx)
		for _, r := range rows {
			sent[r.CustomerID] = r.Hash
		}
		return err
	})
	if err != nil {
		return err
	}
	keep := map[int64]bool{}
	for _, id := range ids {
		keep[id] = true
		var c Customer
		if err := s.DB.InReadTx(ctx, func(tx postgres.Tx) (err error) {
			c, err = BuildCustomer(ctx, tx, id)
			return err
		}); err != nil {
			return err
		}
		hash := hashOf(c)
		if !force && sent[id] == hash {
			continue
		}
		c.UpdatedAt = time.Now()
		if err := s.call(ctx, http.MethodPut, fmt.Sprintf("/api/sync/customers/%d", id), c, nil); err != nil {
			return err
		}
		if err := s.DB.InTx(ctx, func(tx postgres.Tx) error {
			return tx.SavePortalSyncHash(ctx, db.SavePortalSyncHashParams{CustomerID: id, Hash: hash})
		}); err != nil {
			return err
		}
	}
	// Cliente sem conta ativa: sai da VPS.
	for id := range sent {
		if keep[id] {
			continue
		}
		if err := s.call(ctx, http.MethodDelete, fmt.Sprintf("/api/sync/customers/%d", id), nil, nil); err != nil {
			return err
		}
		if err := s.DB.InTx(ctx, func(tx postgres.Tx) error { return tx.DeletePortalSyncHash(ctx, id) }); err != nil {
			return err
		}
	}
	return nil
}

// BuildCustomer monta o que a área do cliente mostra de um cliente: os
// preços do dia (a tabela dele), as lojas, os pedidos dos últimos 90 dias e
// o que falta pagar. Sem a hora (UpdatedAt), para o hash só mudar quando os
// dados mudam.
func BuildCustomer(ctx context.Context, tx postgres.Tx, id int64) (Customer, error) {
	today := price.Today()
	p, err := tx.GetPortalSyncCustomer(ctx, id)
	if err != nil {
		return Customer{}, err
	}
	c := Customer{
		ID: p.ID, Name: p.LegalName, TradeName: p.TradeName, Document: p.Document, Email: p.Email, Phone: p.Phone, WhatsApp: p.Whatsapp,
		Address: Address{PostalCode: p.PostalCode, Street: p.Street, Number: p.Number, Complement: p.Complement, District: p.District,
			City: p.CityName, State: p.StateCode},
		Date: today.Format(time.DateOnly), Stores: []portal.PortalStore{}, Purchases: []portal.PortalPurchaseDetail{},
	}
	if c.Company, err = portal.CompanyName(ctx, tx); err != nil {
		return c, err
	}
	stores, err := tx.ListCustomerStores(ctx, db.ListCustomerStoresParams{CustomerID: id})
	if err != nil {
		return c, err
	}
	for _, st := range stores {
		c.Stores = append(c.Stores, portal.PortalStore{ID: st.ID, Code: st.Code, Name: st.Name})
	}
	if c.Products, err = portal.CatalogFor(ctx, tx, id, today, nil); err != nil {
		return c, err
	}
	rows, err := tx.ListPortalPurchases(ctx, db.ListPortalPurchasesParams{CustomerID: &id, LimitRows: 100})
	if err != nil {
		return c, err
	}
	since := time.Now().Add(-purchasesWindow)
	for _, r := range rows {
		if r.SoldAt.Before(since) && r.OpenAmount.IsZero() {
			continue // antigo e pago: fica no box
		}
		d, err := portal.LoadPurchase(ctx, tx, id, r.ID)
		if err != nil {
			return c, err
		}
		d.ItemCount = r.ItemCount
		c.Purchases = append(c.Purchases, d)
	}
	t, err := tx.PortalOpenTotals(ctx, db.PortalOpenTotalsParams{CustomerID: &id, Today: today})
	if err != nil {
		return c, err
	}
	c.OpenTotal, c.OverdueTotal, c.CashOnly = t.OpenTotal, t.OverdueTotal, t.OverdueTotal.IsPositive()
	return c, nil
}

// --- Respostas das cotações --------------------------------------------------------------

func (s *Syncer) pushStatuses(ctx context.Context) error {
	var rows []db.ListWebOrdersToPushRow
	if err := s.DB.InReadTx(ctx, func(tx postgres.Tx) (err error) {
		rows, err = tx.ListWebOrdersToPush(ctx)
		return err
	}); err != nil {
		return err
	}
	for _, r := range rows {
		st := QuoteStatus{Status: r.Status, BoxOrderID: r.ID, SaleID: r.SaleID, SaleNumber: r.SaleNumber, RejectReason: r.RejectReason, DecidedAt: r.DecidedAt}
		if err := s.call(ctx, http.MethodPut, "/api/sync/quotes/"+*r.PortalQuoteID, st, nil); err != nil {
			return err
		}
		status := r.Status
		if err := s.DB.InTx(ctx, func(tx postgres.Tx) error {
			return tx.MarkWebOrderPushed(ctx, db.MarkWebOrderPushedParams{ID: r.ID, Status: &status})
		}); err != nil {
			return err
		}
	}
	return nil
}

// --- HTTP --------------------------------------------------------------------------------

func (s *Syncer) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(s.URL, "/")+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("%s %s: site answered %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
	}
	return nil
}

func hashOf(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
