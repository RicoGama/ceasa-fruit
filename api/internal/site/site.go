// Package site cuida do catálogo do site institucional.
//
// O site fica numa VPS na internet e o sistema no servidor do box. Quem
// inicia a conexão é sempre o box (de dentro para fora, sem porta aberta):
// o Pusher envia a lista de itens ativos para a VPS quando algo muda (e de
// tempos em tempos, para garantir). A VPS guarda a última lista: se a
// internet do box cair, o site continua mostrando o catálogo.
package site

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
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// ---------------------------------------------------------------------------
// Tipos
// ---------------------------------------------------------------------------

// SiteItem: um item do catálogo do site. Cada item é um produto do
// cadastro; o nome no site é o do produto, a menos que tenha um próprio.
type SiteItem struct {
	ID            int64        `json:"id"`
	ProductID     int64        `json:"productId"`
	ProductName   string       `json:"productName" doc:"Name, variety and grade of the product"`
	ProductActive bool         `json:"productActive" doc:"An inactive product is not shown on the site"`
	Name          *string      `json:"name" doc:"Own name on the site (null = the product name)"`
	DisplayName   string       `json:"displayName" doc:"The name shown on the site"`
	TodayPrice    *money.Money `json:"todayPrice" doc:"Today's price of the stock unit (null = not published today); used by the price sort"`
	Category      string       `json:"category" enum:"fruit,exotic,egg"`
	Description   *string      `json:"description"`
	SelectOption  bool         `json:"selectOption" doc:"Can be quoted in the Faisão Select line"`
	Line          *string      `json:"line" enum:"faisaozinho,select" doc:"The item is a product line (\"Conhecer a linha\")"`
	Position      int32        `json:"position"`
	Active        bool         `json:"active" doc:"Shown on the site"`
	Version       int32        `json:"version"`
}

// SiteItemFields: o que se edita.
type SiteItemFields struct {
	Name         *string `json:"name,omitempty" maxLength:"60" doc:"Own name on the site (empty = the product name)"`
	Category     string  `json:"category" enum:"fruit,exotic,egg"`
	Description  *string `json:"description,omitempty" maxLength:"200"`
	SelectOption bool    `json:"selectOption,omitempty"`
	Line         *string `json:"line,omitempty" enum:"faisaozinho,select"`
	Active       *bool   `json:"active,omitempty" doc:"Shown on the site (empty = true)"`
}

// SiteSync: a situação do envio para o site.
type SiteSync struct {
	Configured    bool       `json:"configured" doc:"SITE_URL and SITE_TOKEN are set"`
	SiteURL       string     `json:"siteUrl"`
	LastSuccessAt *time.Time `json:"lastSuccessAt"`
	LastAttemptAt *time.Time `json:"lastAttemptAt"`
	LastError     *string    `json:"lastError"`
	LastErrorAt   *time.Time `json:"lastErrorAt"`
	Pending       bool       `json:"pending" doc:"The catalog changed after the last successful push"`
}

// OffSiteProduct: produto ativo que ainda não está no site.
type OffSiteProduct struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category" doc:"Product category (fruit, vegetable, leafy, egg, other)"`
}

type itemsOutput struct {
	Body struct {
		SortMode string           `json:"sortMode" enum:"manual,name,price_asc,price_desc" doc:"Order of the products on the site"`
		Items    []SiteItem       `json:"items"`
		Products []OffSiteProduct `json:"products" doc:"Active products not on the site yet"`
		Sync     SiteSync         `json:"sync"`
	}
}

type itemOutput struct{ Body SiteItem }

type createInput struct {
	Body struct {
		ProductID int64 `json:"productId"`
		SiteItemFields
	}
}

type updateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		SiteItemFields
		Version int32 `json:"version" minimum:"1"`
	}
}

type bulkInput struct {
	Body struct {
		ProductIDs []int64 `json:"productIds" minItems:"1" maxItems:"5000"`
		Category   *string `json:"category,omitempty" enum:"fruit,exotic,egg" doc:"Site category for all (empty = eggs in egg, the rest in fruit)"`
	}
}

type bulkOutput struct {
	Body struct {
		Added int64 `json:"added" doc:"Products put on the site (inactive ones and the ones already there are skipped)"`
	}
}

type sortInput struct {
	Body struct {
		SortMode string `json:"sortMode" enum:"manual,name,price_asc,price_desc"`
	}
}

type orderInput struct {
	Body struct {
		IDs []int64 `json:"ids" minItems:"1" maxItems:"500" doc:"All item ids in the new order"`
	}
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct {
	db     postgres.DB
	pusher *Pusher
}

// Register: o catálogo do site (permissão site.edit).
func Register(api huma.API, database postgres.DB, pusher *Pusher) {
	h := &handler{db: database, pusher: pusher}
	tags := []string{"Site"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-site-items", Method: http.MethodGet, Path: "/site/items",
		Summary: "Items of the public site catalog, with the push status", Tags: tags,
	}, auth.SiteEdit), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-site-item", Method: http.MethodPost, Path: "/site/items",
		Summary: "Add an item to the site catalog", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.SiteEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "add-products-to-site", Method: http.MethodPost, Path: "/site/items-bulk",
		Summary: "Put several products on the site at once", Tags: tags,
	}, auth.SiteEdit), h.bulk)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-site-item", Method: http.MethodPut, Path: "/site/items/{id}",
		Summary: "Change an item of the site catalog", Tags: tags,
	}, auth.SiteEdit), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "order-site-items", Method: http.MethodPut, Path: "/site/items-order",
		Summary: "Reorder the site catalog", Tags: tags,
	}, auth.SiteEdit), h.order)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "set-site-sort", Method: http.MethodPut, Path: "/site/sort",
		Summary: "Choose the order of the products on the site", Tags: tags,
	}, auth.SiteEdit), h.sort)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "push-site-catalog", Method: http.MethodPost, Path: "/site/push",
		Summary: "Send the catalog to the site now", Tags: tags,
	}, auth.SiteEdit), h.push)
}

func (h *handler) list(ctx context.Context, _ *struct{}) (*itemsOutput, error) {
	out := &itemsOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListSiteItems(ctx, price.Today())
		if err != nil {
			return err
		}
		out.Body.Items = make([]SiteItem, 0, len(rows))
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, fromRow(r))
		}
		off, err := tx.ListProductsOffSite(ctx)
		if err != nil {
			return err
		}
		out.Body.Products = make([]OffSiteProduct, 0, len(off))
		for _, p := range off {
			out.Body.Products = append(out.Body.Products, OffSiteProduct{ID: p.ID, Name: p.Name, Category: p.Category})
		}
		st, err := tx.GetSiteSync(ctx)
		if err != nil {
			return err
		}
		out.Body.SortMode = st.SortMode
		out.Body.Sync, err = h.syncStatus(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*itemOutput, error) {
	f := clean(in.Body.SiteItemFields)
	var out SiteItem
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		id, err := tx.CreateSiteItem(ctx, db.CreateSiteItemParams{
			ProductID: in.Body.ProductID, Name: f.Name, Category: f.Category, Description: f.Description, SelectOption: f.SelectOption, Line: f.Line, Active: f.Active == nil || *f.Active,
		})
		if err != nil {
			return mapError(err)
		}
		r, err := tx.GetSiteItem(ctx, id)
		out = fromGet(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	h.pusher.Kick()
	return &itemOutput{Body: out}, nil
}

func (h *handler) bulk(ctx context.Context, in *bulkInput) (*bulkOutput, error) {
	out := &bulkOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.AddProductsToSite(ctx, db.AddProductsToSiteParams{ProductIds: in.Body.ProductIDs, Category: in.Body.Category})
		out.Body.Added = n
		return err
	})
	if err != nil {
		return nil, err
	}
	h.pusher.Kick()
	return out, nil
}

func (h *handler) update(ctx context.Context, in *updateInput) (*itemOutput, error) {
	f := clean(in.Body.SiteItemFields)
	var out SiteItem
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.UpdateSiteItem(ctx, db.UpdateSiteItemParams{
			ID: in.ID, Name: f.Name, Category: f.Category, Description: f.Description, SelectOption: f.SelectOption,
			Line: f.Line, Active: f.Active == nil || *f.Active, Version: in.Body.Version,
		})
		if err != nil {
			return mapError(err)
		}
		if n == 0 {
			if _, err := tx.GetSiteItem(ctx, in.ID); errors.Is(err, pgx.ErrNoRows) {
				return huma.Error404NotFound("not found")
			}
			return postgres.StaleError()
		}
		r, err := tx.GetSiteItem(ctx, in.ID)
		out = fromGet(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	h.pusher.Kick()
	return &itemOutput{Body: out}, nil
}

func (h *handler) order(ctx context.Context, in *orderInput) (*itemsOutput, error) {
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		for i, id := range in.Body.IDs {
			if err := tx.SetSiteItemPosition(ctx, db.SetSiteItemPositionParams{ID: id, Position: int32((i + 1) * 10)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	h.pusher.Kick()
	return h.list(ctx, nil)
}

func (h *handler) sort(ctx context.Context, in *sortInput) (*itemsOutput, error) {
	if err := h.db.InTx(ctx, func(tx postgres.Tx) error { return tx.SetSiteSortMode(ctx, in.Body.SortMode) }); err != nil {
		return nil, err
	}
	h.pusher.Kick()
	return h.list(ctx, nil)
}

func (h *handler) push(ctx context.Context, _ *struct{}) (*itemsOutput, error) {
	if !h.pusher.Configured() {
		return nil, huma.Error409Conflict("the site address is not configured (SITE_URL, SITE_TOKEN)")
	}
	if err := h.pusher.PushOnce(ctx, true); err != nil {
		return nil, huma.Error502BadGateway("could not reach the site: " + err.Error())
	}
	return h.list(ctx, nil)
}

func (h *handler) syncStatus(ctx context.Context, tx postgres.Tx) (SiteSync, error) {
	s, err := tx.GetSiteSync(ctx)
	if err != nil {
		return SiteSync{}, err
	}
	out := SiteSync{
		Configured: h.pusher.Configured(), SiteURL: h.pusher.URL, LastSuccessAt: s.LastSuccessAt, LastAttemptAt: s.LastAttemptAt,
		LastError: s.LastError, LastErrorAt: s.LastErrorAt,
	}
	cat, err := buildCatalog(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Pending = s.LastHash == nil || *s.LastHash != cat.Hash
	return out, nil
}

func clean(f SiteItemFields) SiteItemFields {
	f.Name = trimmed(f.Name)
	f.Description = trimmed(f.Description)
	return f
}

// trimmed: tira os espaços; texto vazio vira nil.
func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	if t := strings.TrimSpace(*s); t != "" {
		return &t
	}
	return nil
}

func fromGet(r db.GetSiteItemRow) SiteItem {
	return fromRow(db.ListSiteItemsRow{
		ID: r.ID, Name: r.Name, Category: r.Category, Description: r.Description, SelectOption: r.SelectOption, Line: r.Line,
		Position: r.Position, Active: r.Active, Version: r.Version, ProductID: r.ProductID, ProductName: r.ProductName,
		ProductActive: r.ProductActive, DisplayName: r.DisplayName,
	})
}

func fromRow(r db.ListSiteItemsRow) SiteItem {
	return SiteItem{
		ID: r.ID, ProductID: r.ProductID, ProductName: r.ProductName, ProductActive: r.ProductActive, Name: r.Name, DisplayName: r.DisplayName,
		TodayPrice: r.TodayPrice, Category: r.Category, Description: r.Description, SelectOption: r.SelectOption,
		Line: r.Line, Position: r.Position, Active: r.Active, Version: r.Version,
	}
}

func mapError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return huma.Error409Conflict("this product is already on the site")
		case "23503":
			return huma.Error422UnprocessableEntity("product not found")
		}
	}
	return err
}

// ---------------------------------------------------------------------------
// Envio para a VPS
// ---------------------------------------------------------------------------

// Catalog: o que vai para o site (só os itens ativos, sem nada interno).
type Catalog struct {
	Hash        string        `json:"hash"`
	GeneratedAt time.Time     `json:"generatedAt"`
	Items       []CatalogItem `json:"items"`
}

// CatalogItem: um item como o site mostra. ID é o id do PRODUTO (a cotação
// que vier do site já aponta para o produto do cadastro).
type CatalogItem struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Category     string  `json:"category"`
	Description  *string `json:"description"`
	SelectOption bool    `json:"selectOption"`
	Line         *string `json:"line"`
	// Faisão Select hoje: "available" (tem caixa Select livre), "sold_out"
	// ou vazio (o item não é cotado na linha Select, ou o produto não é
	// elegível no cadastro).
	SelectStatus *string `json:"selectStatus"`
}

func buildCatalog(ctx context.Context, tx postgres.Tx) (Catalog, error) {
	rows, err := tx.ListActiveSiteItems(ctx, price.Today())
	if err != nil {
		return Catalog{}, err
	}
	c := Catalog{Items: make([]CatalogItem, 0, len(rows))}
	for _, r := range rows {
		it := CatalogItem{
			ID: r.ProductID, Name: r.DisplayName, Category: r.Category, Description: r.Description, SelectOption: r.SelectOption, Line: r.Line,
		}
		if r.SelectOption && r.SelectEligible {
			st := "sold_out"
			if r.SelectAvailable {
				st = "available"
			}
			it.SelectStatus = &st
		}
		c.Items = append(c.Items, it)
	}
	b, err := json.Marshal(c.Items)
	if err != nil {
		return c, err
	}
	sum := sha256.Sum256(b)
	c.Hash = hex.EncodeToString(sum[:])
	return c, nil
}

// Pusher envia o catálogo para o site (VPS).
type Pusher struct {
	DB       postgres.DB
	URL      string // endereço do site, ex.: https://irmaosfaisao.com.br
	Token    string // segredo combinado com o site (SITE_TOKEN)
	Logger   *slog.Logger
	Interval time.Duration // confere mudanças (padrão 1 min)
	Refresh  time.Duration // reenvia mesmo sem mudança (padrão 30 min)
	Client   *http.Client

	kickOnce sync.Once
	kick     chan struct{}
}

func (p *Pusher) kickCh() chan struct{} {
	p.kickOnce.Do(func() { p.kick = make(chan struct{}, 1) })
	return p.kick
}

// Configured diz se há site para onde enviar.
func (p *Pusher) Configured() bool { return p != nil && p.URL != "" && p.Token != "" }

// Kick pede um envio logo (depois de uma alteração), sem esperar a rodada.
func (p *Pusher) Kick() {
	if p == nil {
		return
	}
	select {
	case p.kickCh() <- struct{}{}:
	default:
	}
}

// Notify recebe os avisos de mudança do banco (os mesmos que atualizam as
// telas em tempo real) e pede um envio quando o que mudou aparece no site:
// os itens do catálogo, os produtos (nome, inativar), o preço do dia (ordem
// por preço) e o estoque e as vendas (Select disponível ou esgotado). Só
// envia de novo se o catálogo mudou (o hash). "resync": o aviso pode ter se
// perdido; confere de novo.
func (p *Pusher) Notify(topic string) {
	switch topic {
	case "site", "products", "daily_prices", "stock", "sales", "resync":
		p.Kick()
	}
}

// Espera entre um aviso e o envio: junta várias mudanças seguidas (pôr
// vários produtos, publicar o preço do dia inteiro) num envio só.
const kickDebounce = 300 * time.Millisecond

// Run envia quando algo muda e de tempos em tempos, até o ctx acabar. Se o
// site não responder, tenta de novo logo (5s, 10s, 20s... até o intervalo
// normal), em vez de esperar a próxima rodada.
func (p *Pusher) Run(ctx context.Context) {
	if p.Interval <= 0 {
		p.Interval = time.Minute
	}
	if p.Refresh <= 0 {
		p.Refresh = 30 * time.Minute
	}
	kick := p.kickCh()
	p.Logger.Info("site: sending the catalog", "to", p.URL)
	retry := 5 * time.Second
	for {
		wait := p.Interval
		if err := p.PushOnce(ctx, false); err != nil && ctx.Err() == nil {
			p.Logger.Warn("site: push failed", "error", err, "retry_in", retry)
			wait = min(retry, p.Interval)
			retry = min(retry*2, p.Interval)
		} else {
			retry = 5 * time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-kick:
			timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-time.After(kickDebounce):
			}
			select { // os avisos que chegaram na espera vão no mesmo envio
			case <-kick:
			default:
			}
		}
	}
}

// PushOnce envia se o catálogo mudou desde o último envio certo (ou se
// passou o tempo de reenvio, ou se force).
func (p *Pusher) PushOnce(ctx context.Context, force bool) error {
	var (
		cat  Catalog
		sync db.SiteSync
	)
	err := p.DB.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		if sync, err = tx.GetSiteSync(ctx); err != nil {
			return err
		}
		cat, err = buildCatalog(ctx, tx)
		return err
	})
	if err != nil {
		return err
	}
	refresh := p.Refresh
	if refresh <= 0 {
		refresh = 30 * time.Minute
	}
	stale := sync.LastSuccessAt == nil || time.Since(*sync.LastSuccessAt) > refresh
	if !force && !stale && sync.LastHash != nil && *sync.LastHash == cat.Hash {
		return nil
	}
	cat.GeneratedAt = time.Now()
	sendErr := p.send(ctx, cat)
	// O erro fica gravado (a tela mostra); a transação precisa terminar bem
	// para isso, e só depois o erro do envio volta para quem chamou.
	err = p.DB.InTx(ctx, func(tx postgres.Tx) error {
		if sendErr != nil {
			msg := sendErr.Error()
			return tx.SaveSiteSyncError(ctx, &msg)
		}
		return tx.SaveSiteSyncSuccess(ctx, &cat.Hash)
	})
	if sendErr != nil {
		return sendErr
	}
	return err
}

func (p *Pusher) send(ctx context.Context, cat Catalog) error {
	body, err := json.Marshal(cat)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimSuffix(p.URL, "/")+"/api/catalog", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.Token)
	client := p.Client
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
		return fmt.Errorf("site answered %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}
