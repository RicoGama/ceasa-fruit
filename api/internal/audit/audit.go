// Package audit mostra o histórico de alterações gravado pelo gatilho
// audit_row (migration 00013): quem mudou o quê, quando, de quanto para quanto.
//
// Duas rotas:
//   - GET /audit/{entityType}/{entityId}: o histórico de um cadastro (aba
//     "Histórico" do fornecedor, produto...). Quem pode ver o cadastro pode
//     ver o histórico dele.
//   - GET /audit: tudo, com filtros (tela do administrador).
//
// Tudo o que um "salvar" gravou (pessoa + fornecedor + contatos) tem o mesmo
// tx_id: vira um evento só, com a lista do que mudou em cada tabela.
package audit

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// Quem pode ver o histórico de cada tipo de cadastro (qualquer uma das
// permissões). Quem tem audit.view vê tudo.
var entityPermissions = map[string][]auth.Permission{
	"party":   {auth.SuppliersView, auth.CustomersView},
	"product": {auth.ProductsView},
	"user":    {auth.UsersManage},
	"role":    {auth.UsersManage},
	"company": {auth.CompanyEdit},
	"vehicle": {auth.FleetView},
	"driver":  {auth.FleetView},
	// certificado digital: só o arquivo e a senha ficam de fora do histórico
	"certificate": {auth.CertificateManage},
	// condições de pagamento: quem cadastra vê o histórico
	"payment_term": {auth.PaymentTermsEdit},
	// locais de estoque
	"stock_location": {auth.StockLocationsEdit},
	// boxes (unidades)
	"unit": {auth.StockLocationsEdit},
	// cheques: quem vê os cheques vê o caminho de cada um
	"check": {auth.ChecksView},
	// vendas: itens e parcelas entram no histórico da venda
	"sale": {auth.SalesView},
	// tabelas de preço (o preço do dia entra no histórico do produto)
	"price_table": {auth.SalesView},
	// caixa do turno: quem vê as contas a receber
	"cash_session": {auth.ReceivablesView},
	// balcões de faturamento
	"cash_register": {auth.ReceivablesView},
	// estoque: o lote (com as movimentações) e a entrada de mercadoria
	"lot":         {auth.StockView},
	"stock_entry": {auth.StockView},
	// transferência entre boxes (com os itens)
	"stock_transfer": {auth.StockView},
	// pedido de compra ao fornecedor (com as linhas)
	"purchase_order": {auth.PurchasesView},
	"portal_signup":  {auth.CustomersView},
	"proposal":       {auth.SalesView},
	"day_color":      {auth.StockView},
	// fiscal: configuração, regras de imposto e notas
	"fiscal_settings": {auth.FiscalEdit},
	// frete por km: quem mexe nos preços
	"delivery_settings": {auth.PricesEdit},
	"tax_group":         {auth.ProductsView},
	"invoice":           {auth.InvoicesView},
	"web_order":         {auth.SalesView},
	"inbox_order":       {auth.SalesView},
	"store_order":       {auth.SalesView},
	"site_item":         {auth.SiteEdit},
	"card_acquirer":     {auth.CardFeesEdit},
}

// Campos que apontam para outro cadastro: a resposta traz o nome em refs.
var refFields = map[string]string{
	"product_id":              "product",
	"role_id":                 "role",
	"driver_id":               "driver",
	"city_id":                 "city",
	"supplier_id":             "party",
	"party_id":                "party",
	"uploaded_by":             "user",
	"ispb":                    "bank",
	"default_payment_term_id": "payment_term",
	"payment_term_id":         "payment_term",
	"customer_id":             "party",
	"salesperson_id":          "user",
	"price_table_id":          "price_table",
	"location_id":             "stock_location",
	"unit_id":                 "unit",
	"from_unit_id":            "unit",
	"to_unit_id":              "unit",
	"transfer_id":             "stock_transfer",
	"transferred_from_lot_id": "lot",
	"dest_lot_id":             "lot",
	"lot_id":                  "lot",
	"entry_id":                "stock_entry",
	"purchase_order_id":       "purchase_order",
	"acquirer_id":             "card_acquirer",
	"register_id":             "cash_register",
	"parent_lot_id":           "lot",
	"related_lot_id":          "lot",
	"select_lot_id":           "lot",
	"tax_group_id":            "tax_group",
	"reversed_by":             "user",
	"user_id":                 "user",
	"created_by":              "user",
	"updated_by":              "user",
}

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// AuditField é um campo que mudou. Old/New vêm como estão no banco (texto,
// número, true/false, lista); a tela formata.
type AuditField struct {
	Name string          `json:"name" doc:"Column name, e.g. phone, consignment_commission"`
	Old  json.RawMessage `json:"old,omitempty" doc:"Value before (absent when created)"`
	New  json.RawMessage `json:"new,omitempty" doc:"Value after (absent when deleted)"`
}

// AuditChange é o que aconteceu com uma linha de uma tabela.
type AuditChange struct {
	Table  string       `json:"table" doc:"e.g. parties, party_contacts, suppliers"`
	RowID  *int64       `json:"rowId"`
	Action string       `json:"action" enum:"created,updated,deleted"`
	Fields []AuditField `json:"fields"`
}

// AuditRef é um cadastro com o nome para mostrar.
type AuditRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// AuditEvent é tudo o que uma pessoa gravou num "salvar" de um cadastro.
type AuditEvent struct {
	ID         int64         `json:"id" doc:"Id of the newest row of the event (for keys and pagination)"`
	OccurredAt time.Time     `json:"occurredAt"`
	Actor      *AuditRef     `json:"actor" doc:"null = the system (sync, seed, script)"`
	ByCustomer bool          `json:"byCustomer" doc:"The actor is a customer login (customer portal), not a user"`
	EntityType string        `json:"entityType" enum:"party,product,user,role,company,vehicle,driver,certificate,payment_term,stock_location,check,sale,price_table,cash_session,lot,stock_entry,day_color,fiscal_settings,tax_group,invoice,web_order,site_item,card_acquirer,cash_register,unit,stock_transfer,inbox_order,delivery_settings,store_order,purchase_order,portal_signup,proposal"`
	EntityID   int64         `json:"entityId"`
	EntityName string        `json:"entityName"`
	Changes    []AuditChange `json:"changes"`

	txID int64
}

type historyBody struct {
	Events []AuditEvent `json:"events"`
	// Nomes dos cadastros citados nos campos, por "tipo:id" (ex.: "product:12").
	Refs map[string]string `json:"refs"`
	// Para "carregar mais": passe como ?before=. null = não há mais.
	NextBefore *int64 `json:"nextBefore"`
}

type historyOutput struct{ Body historyBody }

type entityInput struct {
	EntityType string `path:"entityType" enum:"party,product,user,role,company,vehicle,driver,certificate,payment_term,stock_location,check,sale,price_table,cash_session,lot,stock_entry,day_color,fiscal_settings,tax_group,invoice,web_order,site_item,card_acquirer,cash_register,unit,stock_transfer,inbox_order,delivery_settings,store_order,purchase_order,portal_signup,proposal"`
	EntityID   int64  `path:"entityId" minimum:"1"`
	Before     int64  `query:"before" minimum:"0" doc:"Only rows older than this id"`
}

type listInput struct {
	Days       int32  `query:"days" minimum:"1" maximum:"366" default:"7"`
	ActorID    int64  `query:"actorId" minimum:"0" doc:"Only changes made by this user"`
	EntityType string `query:"entityType" enum:"party,product,user,role,company,vehicle,driver,certificate,payment_term,stock_location,check,sale,price_table,cash_session,lot,stock_entry,day_color,fiscal_settings,tax_group,invoice,web_order,site_item,card_acquirer,cash_register,unit,stock_transfer,inbox_order,delivery_settings,store_order,purchase_order,portal_signup,proposal,all" default:"all"`
	Before     int64  `query:"before" minimum:"0"`
}

const (
	entityPageRows = 200
	listPageRows   = 300
)

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct{ db postgres.DB }

// Register adiciona as rotas do histórico. api deve exigir login.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Audit"}

	// Permissão por tipo de cadastro: a rota aceita quem tem qualquer uma
	// delas, e o handler confere a do tipo pedido.
	var any []auth.Permission
	for _, perms := range entityPermissions {
		for _, p := range perms {
			if !slices.Contains(any, p) {
				any = append(any, p)
			}
		}
	}
	any = append(any, auth.AuditView)
	slices.Sort(any)

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-entity-history", Method: http.MethodGet, Path: "/audit/{entityType}/{entityId}",
		Summary:     "AuditChange history of one record",
		Description: "Who changed what and when. Allowed for whoever can see that kind of record.",
		Tags:        tags,
	}, any...), h.entity)

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-history", Method: http.MethodGet, Path: "/audit",
		Summary: "All changes (administrator)", Tags: tags,
	}, auth.AuditView), h.list)
}

func (h *handler) entity(ctx context.Context, in *entityInput) (*historyOutput, error) {
	s, _ := auth.FromContext(ctx)
	if !s.Can(auth.AuditView) && !slices.ContainsFunc(entityPermissions[in.EntityType], func(p auth.Permission) bool { return s.Can(p) }) {
		return nil, huma.Error403Forbidden("you do not have permission for this action")
	}
	var rows []db.AuditLog
	out := &historyOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		rows, err = tx.ListAuditForEntity(ctx, db.ListAuditForEntityParams{
			EntityType: in.EntityType, EntityID: in.EntityID, BeforeID: optional(in.Before), LimitRows: entityPageRows,
		})
		if err != nil {
			return err
		}
		out.Body, err = build(ctx, tx, rows, entityPageRows)
		return err
	})
	return out, err
}

func (h *handler) list(ctx context.Context, in *listInput) (*historyOutput, error) {
	var entity *string
	if in.EntityType != "all" {
		entity = &in.EntityType
	}
	out := &historyOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListAudit(ctx, db.ListAuditParams{
			Since: time.Now().AddDate(0, 0, -int(in.Days)), ActorUserID: optional(in.ActorID),
			EntityType: entity, BeforeID: optional(in.Before), LimitRows: listPageRows,
		})
		if err != nil {
			return err
		}
		out.Body, err = build(ctx, tx, rows, listPageRows)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------------------
// Montagem da resposta
// ---------------------------------------------------------------------------

// build junta as linhas (mais novas primeiro) em eventos e busca os nomes.
func build(ctx context.Context, tx postgres.Tx, rows []db.AuditLog, page int) (historyBody, error) {
	body := historyBody{Events: []AuditEvent{}, Refs: map[string]string{}}
	ids := map[string]map[int64]bool{} // tipo -> ids a buscar o nome
	want := func(kind string, id int64) {
		if ids[kind] == nil {
			ids[kind] = map[int64]bool{}
		}
		ids[kind][id] = true
	}

	for _, r := range rows {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(r.Changes, &raw); err != nil {
			return body, err
		}
		ch := AuditChange{Table: r.TableName, RowID: r.RowID, Action: map[string]string{"I": "created", "U": "updated", "D": "deleted"}[r.Action]}
		for name, v := range raw {
			if name == "id" {
				continue
			}
			f := AuditField{Name: name}
			if r.Action == "U" {
				var pair [2]json.RawMessage
				if err := json.Unmarshal(v, &pair); err != nil {
					return body, err
				}
				f.Old, f.New = nullToEmpty(pair[0]), nullToEmpty(pair[1])
			} else if r.Action == "I" {
				f.New = v
			} else {
				f.Old = v
			}
			// O id do próprio cadastro (party_id do contato da pessoa 42) não
			// é informação: já se sabe de quem é.
			if kind, ok := refFields[name]; ok {
				if kind == r.EntityType && (sameID(f.New, r.EntityID) || sameID(f.Old, r.EntityID)) && r.Action != "U" {
					continue
				}
				for _, v := range []json.RawMessage{f.Old, f.New} {
					if id, ok := asID(v); ok {
						want(kind, id)
					}
				}
			}
			ch.Fields = append(ch.Fields, f)
		}
		sort.Slice(ch.Fields, func(i, j int) bool { return ch.Fields[i].Name < ch.Fields[j].Name })

		n := len(body.Events)
		if n > 0 {
			last := &body.Events[n-1]
			if last.txID == r.TxID && last.EntityType == r.EntityType && last.EntityID == r.EntityID {
				last.Changes = append(last.Changes, ch)
				continue
			}
		}
		ev := AuditEvent{ID: r.ID, OccurredAt: r.OccurredAt, EntityType: r.EntityType, EntityID: r.EntityID, Changes: []AuditChange{ch}, txID: r.TxID}
		switch {
		case r.ActorUserID != nil:
			ev.Actor = &AuditRef{ID: *r.ActorUserID}
			want("user", *r.ActorUserID)
		case r.ActorPortalAccountID != nil: // alteração feita pela área do cliente
			ev.Actor, ev.ByCustomer = &AuditRef{ID: *r.ActorPortalAccountID}, true
			want("portal_account", *r.ActorPortalAccountID)
		}
		want(r.EntityType, r.EntityID)
		body.Events = append(body.Events, ev)
	}

	// Dentro de cada evento, na ordem em que aconteceu.
	for i := range body.Events {
		slices.Reverse(body.Events[i].Changes)
	}
	// Página cheia: pode haver mais. O último evento pode ter ficado pela
	// metade (parte das linhas dele na próxima página): ele sai desta e volta
	// inteiro na próxima.
	if len(rows) == page {
		if len(body.Events) > 1 {
			body.Events = body.Events[:len(body.Events)-1]
			next := minRowID(rows, body.Events[len(body.Events)-1])
			body.NextBefore = &next
		} else {
			last := rows[len(rows)-1].ID
			body.NextBefore = &last
		}
	}

	names, err := lookupNames(ctx, tx, ids)
	if err != nil {
		return body, err
	}
	for i := range body.Events {
		ev := &body.Events[i]
		ev.EntityName = names[key(ev.EntityType, ev.EntityID)]
		if ev.EntityName == "" {
			ev.EntityName = deletedName(ev)
		}
		if ev.Actor != nil && ev.ByCustomer {
			ev.Actor.Name = names[key("portal_account", ev.Actor.ID)]
		} else if ev.Actor != nil {
			ev.Actor.Name = names[key("user", ev.Actor.ID)]
		}
	}
	body.Refs = names
	return body, nil
}

// minRowID: o menor id de linha do evento (as linhas vêm da mais nova para a
// mais antiga, e as de um evento vêm juntas).
func minRowID(rows []db.AuditLog, ev AuditEvent) int64 {
	minID := ev.ID
	for _, r := range rows {
		if r.ID > ev.ID {
			continue
		}
		if r.TxID != ev.txID || r.EntityType != ev.EntityType || r.EntityID != ev.EntityID {
			break
		}
		minID = r.ID
	}
	return minID
}

// lookupNames busca os nomes de todos os cadastros citados, por tipo.
func lookupNames(ctx context.Context, tx postgres.Tx, ids map[string]map[int64]bool) (map[string]string, error) {
	out := map[string]string{}
	for kind, set := range ids {
		list := make([]int64, 0, len(set))
		for id := range set {
			list = append(list, id)
		}
		add := func(id int64, name string) { out[key(kind, id)] = name }
		var err error
		switch kind {
		case "user":
			err = collect(tx.AuditUserNames(ctx, list))(func(r db.AuditUserNamesRow) { add(r.ID, r.Name) })
		case "party":
			err = collect(tx.AuditPartyNames(ctx, list))(func(r db.AuditPartyNamesRow) { add(r.ID, r.Name) })
		case "product":
			err = collect(tx.AuditProductNames(ctx, list))(func(r db.AuditProductNamesRow) { add(r.ID, r.Name) })
		case "role":
			err = collect(tx.AuditRoleNames(ctx, list))(func(r db.AuditRoleNamesRow) { add(r.ID, r.Name) })
		case "driver":
			err = collect(tx.AuditDriverNames(ctx, list))(func(r db.AuditDriverNamesRow) { add(r.ID, r.Name) })
		case "vehicle":
			err = collect(tx.AuditVehicleNames(ctx, list))(func(r db.AuditVehicleNamesRow) { add(r.ID, r.Name) })
		case "company":
			err = collect(tx.AuditCompanyNames(ctx, list))(func(r db.AuditCompanyNamesRow) { add(r.ID, r.Name) })
		case "certificate":
			err = collect(tx.AuditCertificateNames(ctx, list))(func(r db.AuditCertificateNamesRow) { add(r.ID, r.Name) })
		case "portal_account":
			err = collect(tx.AuditPortalAccountNames(ctx, list))(func(r db.AuditPortalAccountNamesRow) { add(r.ID, r.Name) })
		case "site_item":
			err = collect(tx.AuditSiteItemNames(ctx, list))(func(r db.AuditSiteItemNamesRow) { add(r.ID, r.Name) })
		case "web_order":
			err = collect(tx.AuditWebOrderNames(ctx, list))(func(r db.AuditWebOrderNamesRow) { add(r.ID, r.Name) })
		case "tax_group":
			err = collect(tx.AuditTaxGroupNames(ctx, list))(func(r db.AuditTaxGroupNamesRow) { add(r.ID, r.Name) })
		case "invoice":
			err = collect(tx.AuditInvoiceNames(ctx, list))(func(r db.AuditInvoiceNamesRow) { add(r.ID, r.Name) })
		case "day_color":
			err = collect(tx.AuditDayColorNames(ctx, list))(func(r db.AuditDayColorNamesRow) { add(r.ID, r.Name) })
		case "lot":
			err = collect(tx.AuditLotNames(ctx, list))(func(r db.AuditLotNamesRow) { add(r.ID, r.Name) })
		case "stock_entry":
			err = collect(tx.AuditStockEntryNames(ctx, list))(func(r db.AuditStockEntryNamesRow) { add(r.ID, r.Name) })
		case "cash_session":
			err = collect(tx.AuditCashSessionNames(ctx, list))(func(r db.AuditCashSessionNamesRow) { add(r.ID, r.Name) })
		case "price_table":
			err = collect(tx.AuditPriceTableNames(ctx, list))(func(r db.AuditPriceTableNamesRow) { add(r.ID, r.Name) })
		case "sale":
			err = collect(tx.AuditSaleNames(ctx, list))(func(r db.AuditSaleNamesRow) { add(r.ID, r.Name) })
		case "check":
			err = collect(tx.AuditCheckNames(ctx, list))(func(r db.AuditCheckNamesRow) { add(r.ID, r.Name) })
		case "stock_location":
			err = collect(tx.AuditStockLocationNames(ctx, list))(func(r db.AuditStockLocationNamesRow) { add(r.ID, r.Name) })
		case "stock_transfer":
			err = collect(tx.AuditStockTransferNames(ctx, list))(func(r db.AuditStockTransferNamesRow) { add(r.ID, r.Name) })
		case "purchase_order":
			err = collect(tx.AuditPurchaseOrderNames(ctx, list))(func(r db.AuditPurchaseOrderNamesRow) { add(r.ID, r.Name) })
		case "proposal":
			err = collect(tx.AuditProposalNames(ctx, list))(func(r db.AuditProposalNamesRow) { add(r.ID, r.Name) })
		case "portal_signup":
			err = collect(tx.AuditPortalSignupNames(ctx, list))(func(r db.AuditPortalSignupNamesRow) { add(r.ID, r.Name) })
		case "store_order":
			err = collect(tx.AuditStoreOrderNames(ctx, list))(func(r db.AuditStoreOrderNamesRow) { add(r.ID, r.Name) })
		case "inbox_order":
			err = collect(tx.AuditInboxOrderNames(ctx, list))(func(r db.AuditInboxOrderNamesRow) { add(r.ID, r.Name) })
		case "unit":
			err = collect(tx.AuditUnitNames(ctx, list))(func(r db.AuditUnitNamesRow) { add(r.ID, r.Name) })
		case "cash_register":
			err = collect(tx.AuditCashRegisterNames(ctx, list))(func(r db.AuditCashRegisterNamesRow) { add(r.ID, r.Name) })
		case "card_acquirer":
			err = collect(tx.AuditCardAcquirerNames(ctx, list))(func(r db.AuditCardAcquirerNamesRow) { add(r.ID, r.Name) })
		case "payment_term":
			err = collect(tx.AuditPaymentTermNames(ctx, list))(func(r db.AuditPaymentTermNamesRow) { add(r.ID, r.Name) })
		case "bank":
			err = collect(tx.AuditBankNames(ctx, list))(func(r db.AuditBankNamesRow) { add(r.ID, r.Name) })
		case "city":
			err = collect(tx.AuditCityNames(ctx, list))(func(r db.AuditCityNamesRow) { add(r.ID, r.Name) })
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// collect deixa o switch acima curto: recebe (linhas, erro) de uma consulta e
// aplica fn em cada linha.
func collect[T any](rows []T, err error) func(fn func(T)) error {
	return func(fn func(T)) error {
		if err != nil {
			return err
		}
		for _, r := range rows {
			fn(r)
		}
		return nil
	}
}

// deletedName: cadastro que não existe mais (ex.: papel apagado) usa o nome
// que ficou gravado no próprio histórico.
func deletedName(ev *AuditEvent) string {
	for _, c := range ev.Changes {
		for _, f := range c.Fields {
			if f.Name == "name" || f.Name == "plate" || f.Name == "legal_name" {
				var s string
				if json.Unmarshal(f.Old, &s) == nil && s != "" {
					return s
				}
				if json.Unmarshal(f.New, &s) == nil && s != "" {
					return s
				}
			}
		}
	}
	return "#" + strconv.FormatInt(ev.EntityID, 10)
}

func key(kind string, id int64) string { return kind + ":" + strconv.FormatInt(id, 10) }

func asID(v json.RawMessage) (int64, bool) {
	var id int64
	if len(v) == 0 {
		return 0, false
	}
	if json.Unmarshal(v, &id) == nil {
		return id, true
	}
	// Chave em texto só de dígitos (o ISPB do banco, "60701190").
	var s string
	if json.Unmarshal(v, &s) != nil || s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

func sameID(v json.RawMessage, id int64) bool {
	got, ok := asID(v)
	return ok && got == id
}

// nullToEmpty: "null" vira ausente (a tela mostra "vazio").
func nullToEmpty(v json.RawMessage) json.RawMessage {
	if string(v) == "null" {
		return nil
	}
	return v
}

func optional(v int64) *int64 {
	if v <= 0 {
		return nil
	}
	return &v
}
