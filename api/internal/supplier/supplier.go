// Package supplier expõe os endpoints de CRUD de fornecedores usando o Huma.
//
// Como o Huma funciona, resumindo: cada endpoint é uma função Go comum
//
//	func(ctx context.Context, in *AlgumInput) (*AlgumOutput, error)
//
// O Huma lê path/query/header/body para dentro de AlgumInput (usando as struct
// tags), valida, chama a função e serializa AlgumOutput de volta para JSON.
// As mesmas tags geram o documento OpenAPI em /openapi.json.
//
// Um fornecedor é uma pessoa (pacote party: identificação, endereço,
// contatos, pagamento) + os dados de fornecedor (tipo, consignação, prazo...).
package supplier

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/party"
	"github.com/RicoGama/ceasa-fruit/api/internal/paymentterm"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// Store é o que os handlers precisam do banco de dados.
// Declarar uma interface pequena do lado de quem USA é Go idiomático
// ("aceite interfaces, retorne structs"): *db.Queries satisfaz essa interface
// em produção, e os testes podem passar uma implementação falsa.
type Store interface {
	party.Store
	BumpPartyVersion(ctx context.Context, id int64) error
	CreateSupplier(ctx context.Context, arg db.CreateSupplierParams) error
	UpdateSupplier(ctx context.Context, arg db.UpdateSupplierParams) (int64, error)
	GetSupplier(ctx context.Context, id int64) (db.GetSupplierRow, error)
	ListSuppliers(ctx context.Context, arg db.ListSuppliersParams) ([]db.ListSuppliersRow, error)
	CountSuppliers(ctx context.Context, arg db.CountSuppliersParams) (int64, error)
	DeactivateSupplier(ctx context.Context, partyID int64) (int64, error)
	ListPartyContacts(ctx context.Context, partyID int64) ([]db.PartyContact, error)
	GetPaymentTerm(ctx context.Context, id int64) (db.PaymentTerm, error)
}

// TxFunc abre uma transação e entrega um Store para usar dentro dela: ou tudo
// dá certo, ou nada é gravado. Em produção usa o banco; nos testes, um falso.
type TxFunc func(ctx context.Context, fn func(Store) error) error

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// SupplierFields são os campos editáveis: os da pessoa (embutidos, aparecem "achatados"
// no JSON) + os de fornecedor.
type SupplierFields struct {
	party.Fields

	SupplierType          string         `json:"supplierType,omitempty" enum:"producer,wholesaler,cooperative,importer,other" default:"producer"`
	DefaultPurchaseMode   string         `json:"defaultPurchaseMode,omitempty" enum:"direct,consignment" default:"direct" doc:"direct = buys the goods; consignment = sells first and pays later minus commission"`
	ConsignmentCommission *money.Percent `json:"consignmentCommission,omitempty" doc:"Commission in % kept on consignment sales (\"12.5\" = 12.5%)"`
	DefaultPaymentTermID  *int64         `json:"defaultPaymentTermId,omitempty" minimum:"1" doc:"Default payment term (GET /payment-terms); each purchase can use another"`
	CeasaPavilion         *string        `json:"ceasaPavilion,omitempty" maxLength:"30"`
	CeasaBox              *string        `json:"ceasaBox,omitempty" maxLength:"30"`
	Status                string         `json:"status,omitempty" enum:"active,inactive,blocked" default:"active"`
	BlockedReason         *string        `json:"blockedReason,omitempty" maxLength:"500"`
}

// normalize valida a pessoa e as regras de fornecedor.
func (f *SupplierFields) normalize() []error {
	errs := f.Fields.Normalize()
	fail := func(location, message string) {
		errs = append(errs, &huma.ErrorDetail{Location: "body." + location, Message: message})
	}

	if f.SupplierType == "" {
		f.SupplierType = "producer"
	}
	if f.DefaultPurchaseMode == "" {
		f.DefaultPurchaseMode = "direct"
	}
	if f.Status == "" {
		f.Status = "active"
	}
	f.CeasaPavilion = trimmed(f.CeasaPavilion)
	f.CeasaBox = trimmed(f.CeasaBox)
	f.BlockedReason = trimmed(f.BlockedReason)

	if f.DefaultPurchaseMode == "consignment" && f.ConsignmentCommission == nil {
		fail("consignmentCommission", "commission is required for consignment")
	}
	if c := f.ConsignmentCommission; c != nil && !c.Between(0, money.PercentFromInt(100)) {
		fail("consignmentCommission", "commission must be between 0 and 100")
	}
	if f.Status == "blocked" && f.BlockedReason == nil {
		fail("blockedReason", "reason is required when blocked")
	}
	if f.Status != "blocked" {
		f.BlockedReason = nil
	}
	return errs
}

// Supplier é o fornecedor completo, como a API devolve.
type Supplier struct {
	ID int64 `json:"id"`
	party.Party
	SupplierType          string                      `json:"supplierType" enum:"producer,wholesaler,cooperative,importer,other"`
	DefaultPurchaseMode   string                      `json:"defaultPurchaseMode" enum:"direct,consignment"`
	ConsignmentCommission *money.Percent              `json:"consignmentCommission"`
	DefaultPaymentTerm    *paymentterm.PaymentTermRef `json:"defaultPaymentTerm"`
	CeasaPavilion         *string                     `json:"ceasaPavilion"`
	CeasaBox              *string                     `json:"ceasaBox"`
	Status                string                      `json:"status" enum:"active,inactive,blocked"`
	BlockedReason         *string                     `json:"blockedReason"`
	// O mesmo cadastro também é cliente: mudar nome, endereço ou contatos
	// aqui muda lá também.
	AlsoCustomer bool `json:"alsoCustomer"`
	party.Timestamps
}

// SupplierSummary é a versão resumida, usada na listagem.
type SupplierSummary struct {
	ID                  int64       `json:"id"`
	PersonType          string      `json:"personType" enum:"individual,company"`
	Document            *string     `json:"document"`
	LegalName           string      `json:"legalName"`
	TradeName           *string     `json:"tradeName"`
	Phone               *string     `json:"phone"`
	Whatsapp            *string     `json:"whatsapp"`
	City                *party.City `json:"city"`
	SupplierType        string      `json:"supplierType" enum:"producer,wholesaler,cooperative,importer,other"`
	DefaultPurchaseMode string      `json:"defaultPurchaseMode" enum:"direct,consignment"`
	Status              string      `json:"status" enum:"active,inactive,blocked"`
	AlsoCustomer        bool        `json:"alsoCustomer"`
}

// --- Entradas e saídas de cada operação --------------------------------------

type listSuppliersInput struct {
	Search string `query:"search" maxLength:"100" doc:"Name or nickname (contains, accent-insensitive) or document (prefix)"`
	Status string `query:"status" enum:"active,inactive,blocked,all" default:"active"`
	// "Quem tem chuchu?": só fornecedores ligados a este produto.
	ProductID int64 `query:"productId" minimum:"0" doc:"Only suppliers that supply this product"`
	Limit     int32 `query:"limit" minimum:"1" maximum:"100" default:"20"`
	Offset    int32 `query:"offset" minimum:"0" default:"0"`
}

type listSuppliersOutput struct {
	Body struct {
		Items  []SupplierSummary `json:"items"`
		Total  int64             `json:"total"`
		Limit  int32             `json:"limit"`
		Offset int32             `json:"offset"`
	}
}

type idInput struct {
	ID int64 `path:"id" minimum:"1"`
}

type supplierOutput struct {
	Body Supplier
}

// SupplierCreate são os campos editáveis + (opcional) a pessoa já cadastrada
// que vai virar fornecedor (ex.: um cliente com o mesmo CNPJ).
type SupplierCreate struct {
	SupplierFields
	party.Existing
}

type createInput struct {
	Body SupplierCreate
}

// Resolve é chamado pelo Huma depois da validação das tags (implementa huma.Resolver).
// O receiver ponteiro (*createInput) permite alterar a entrada no lugar.
func (in *createInput) Resolve(huma.Context) []error {
	return append(in.Body.normalize(), in.Body.Existing.Validate()...)
}

// SupplierUpdate são os campos editáveis + a versão que a tela leu.
type SupplierUpdate struct {
	SupplierFields
	Version int32 `json:"version" minimum:"1" doc:"The version read; 409 if someone saved in between"`
}

type updateInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body SupplierUpdate
}

func (in *updateInput) Resolve(huma.Context) []error {
	return in.Body.normalize()
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

type handler struct {
	tx TxFunc
}

// Register adiciona todas as rotas de fornecedor na API do Huma.
// A api recebida deve ser um grupo que exige login.
func Register(api huma.API, tx TxFunc) {
	h := &handler{tx: tx}
	tags := []string{"Suppliers"}

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-suppliers", Method: http.MethodGet, Path: "/suppliers",
		Summary: "List suppliers", Tags: tags,
	}, auth.SuppliersView), h.list)

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-supplier", Method: http.MethodGet, Path: "/suppliers/{id}",
		Summary: "Get a supplier", Tags: tags,
	}, auth.SuppliersView), h.get)

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-supplier", Method: http.MethodPost, Path: "/suppliers",
		Summary: "Create a supplier", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.SuppliersEdit), h.create)

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-supplier", Method: http.MethodPut, Path: "/suppliers/{id}",
		Summary: "Update a supplier", Tags: tags,
	}, auth.SuppliersEdit), h.update)

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "deactivate-supplier", Method: http.MethodDelete, Path: "/suppliers/{id}",
		Summary:     "Deactivate a supplier",
		Description: "Soft delete: the supplier is marked inactive, never removed, to preserve history.",
		Tags:        tags, DefaultStatus: http.StatusNoContent,
	}, auth.SuppliersEdit), h.deactivate)
}

// list é um *método* de handler: (h *handler) é o receiver, parecido com o "this".
func (h *handler) list(ctx context.Context, in *listSuppliersInput) (*listSuppliersOutput, error) {
	var productID *int64
	if in.ProductID > 0 {
		productID = &in.ProductID
	}

	var search *string
	if s := strings.TrimSpace(in.Search); s != "" {
		search = &s
	}
	var status *string // nil = sem filtro ("all")
	if in.Status != "all" {
		status = &in.Status
	}

	var rows []db.ListSuppliersRow
	var total int64
	// A função anônima "enxerga" rows e total de fora (closure) e os preenche.
	err := h.tx(ctx, func(s Store) error {
		var err error
		rows, err = s.ListSuppliers(ctx, db.ListSuppliersParams{
			Search: search, Status: status, ProductID: productID,
			LimitRows: in.Limit, OffsetRows: in.Offset,
		})
		if err != nil {
			return err
		}
		total, err = s.CountSuppliers(ctx, db.CountSuppliersParams{Search: search, Status: status, ProductID: productID})
		return err
	})
	if err != nil {
		return nil, err
	}

	out := &listSuppliersOutput{}
	// make com tamanho 0 para que um resultado vazio vire [] no JSON, e não null.
	out.Body.Items = make([]SupplierSummary, 0, len(rows))
	for _, r := range rows {
		item := SupplierSummary{
			ID: r.PartyID, PersonType: r.PersonType, Document: r.Document, LegalName: r.LegalName,
			TradeName: r.TradeName, Phone: r.Phone, Whatsapp: r.Whatsapp,
			SupplierType: r.SupplierType, DefaultPurchaseMode: r.DefaultPurchaseMode, Status: r.Status,
			AlsoCustomer: r.IsCustomer,
		}
		if r.CityName != nil && r.CityState != nil {
			item.City = &party.City{Name: *r.CityName, State: *r.CityState}
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	out.Body.Total = total
	out.Body.Limit = in.Limit
	out.Body.Offset = in.Offset
	return out, nil
}

func (h *handler) get(ctx context.Context, in *idInput) (*supplierOutput, error) {
	var out Supplier
	err := h.tx(ctx, func(s Store) error {
		var err error
		out, err = load(ctx, s, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &supplierOutput{Body: out}, nil
}

// create grava pessoa + fornecedor + contatos na mesma transação: ou tudo, ou nada.
func (h *handler) create(ctx context.Context, in *createInput) (*supplierOutput, error) {
	f := &in.Body
	var out Supplier
	err := h.tx(ctx, func(s Store) error {
		// Pessoa nova, ou a que já existe (mesmo CNPJ de um cliente).
		partyID, err := party.Save(ctx, s, &f.Fields, f.Existing)
		if err != nil {
			return err
		}
		if err := paymentterm.Check(ctx, s, f.DefaultPaymentTermID, nil, "body.defaultPaymentTermId"); err != nil {
			return err
		}
		err = s.CreateSupplier(ctx, db.CreateSupplierParams{
			PartyID: partyID, SupplierType: f.SupplierType,
			DefaultPurchaseMode: f.DefaultPurchaseMode, ConsignmentCommission: f.ConsignmentCommission,
			DefaultPaymentTermID: f.DefaultPaymentTermID, CeasaPavilion: f.CeasaPavilion, CeasaBox: f.CeasaBox,
			Status: f.Status, BlockedReason: f.BlockedReason,
		})
		if err != nil {
			return err
		}
		out, err = load(ctx, s, partyID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &supplierOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *updateInput) (*supplierOutput, error) {
	f := &in.Body
	var out Supplier
	err := h.tx(ctx, func(s Store) error {
		// 1. "Reserva" a edição: só passa se ninguém salvou depois que a tela
		//    leu (versão igual). Assim a alteração de outra pessoa nunca some.
		n, err := s.ClaimPartyVersion(ctx, db.ClaimPartyVersionParams{ID: in.ID, Version: f.Version})
		if err != nil {
			return err
		}
		if n == 0 {
			// Não existe (404) ou a versão mudou (409)?
			if _, err := s.GetSupplier(ctx, in.ID); err != nil {
				return err
			}
			return postgres.StaleError()
		}
		current, err := s.GetSupplier(ctx, in.ID)
		if err != nil {
			return err
		}
		if err := paymentterm.Check(ctx, s, f.DefaultPaymentTermID, current.Supplier.DefaultPaymentTermID, "body.defaultPaymentTermId"); err != nil {
			return err
		}

		// 2. Fornecedor: se a pessoa existe mas não é fornecedor, 404.
		n, err = s.UpdateSupplier(ctx, db.UpdateSupplierParams{
			PartyID: in.ID, SupplierType: f.SupplierType,
			DefaultPurchaseMode: f.DefaultPurchaseMode, ConsignmentCommission: f.ConsignmentCommission,
			DefaultPaymentTermID: f.DefaultPaymentTermID, CeasaPavilion: f.CeasaPavilion, CeasaBox: f.CeasaBox,
			Status: f.Status, BlockedReason: f.BlockedReason,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return pgx.ErrNoRows
		}
		if _, err := s.UpdateParty(ctx, f.UpdateParams(in.ID)); err != nil {
			return err
		}
		if err := party.SaveContacts(ctx, s, in.ID, f.Contacts); err != nil {
			return err
		}
		if err := party.SaveBankAccounts(ctx, s, in.ID, f.BankAccounts); err != nil {
			return err
		}
		out, err = load(ctx, s, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &supplierOutput{Body: out}, nil
}

// deactivate devolve *struct{}: uma saída vazia, ou seja, resposta sem corpo.
func (h *handler) deactivate(ctx context.Context, in *idInput) (*struct{}, error) {
	var n int64
	err := h.tx(ctx, func(s Store) error {
		var err error
		n, err = s.DeactivateSupplier(ctx, in.ID)
		if err != nil || n == 0 {
			return err
		}
		// Quem estiver com o cadastro aberto recebe 409 ao salvar, em vez de
		// reativar o fornecedor sem perceber.
		return s.BumpPartyVersion(ctx, in.ID)
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, huma.Error404NotFound("supplier not found")
	}
	return nil, nil
}

// ---------------------------------------------------------------------------
// Funções auxiliares
// ---------------------------------------------------------------------------

// load busca o fornecedor completo (com cidade e contatos).
func load(ctx context.Context, s Store, id int64) (Supplier, error) {
	row, err := s.GetSupplier(ctx, id)
	if err != nil {
		return Supplier{}, err
	}
	contacts, err := s.ListPartyContacts(ctx, id)
	if err != nil {
		return Supplier{}, err
	}
	accounts, err := s.ListPartyBankAccounts(ctx, &id)
	if err != nil {
		return Supplier{}, err
	}
	sup := row.Supplier
	term, err := paymentterm.LoadRef(ctx, s, sup.DefaultPaymentTermID)
	if err != nil {
		return Supplier{}, err
	}
	return Supplier{
		ID:                    sup.PartyID,
		Party:                 party.FromDB(row.Party, row.CityName, row.CityState, contacts, accounts),
		SupplierType:          sup.SupplierType,
		DefaultPurchaseMode:   sup.DefaultPurchaseMode,
		ConsignmentCommission: sup.ConsignmentCommission,
		DefaultPaymentTerm:    term,
		CeasaPavilion:         sup.CeasaPavilion,
		CeasaBox:              sup.CeasaBox,
		Status:                sup.Status,
		BlockedReason:         sup.BlockedReason,
		AlsoCustomer:          row.IsCustomer,
		Timestamps:            party.Timestamps{CreatedAt: sup.CreatedAt, UpdatedAt: sup.UpdatedAt},
	}, nil
}

// Códigos de erro do PostgreSQL que viram respostas específicas.
const (
	uniqueViolation     = "23505"
	foreignKeyViolation = "23503"
)

// mapError traduz erros do banco em erros HTTP.
// Qualquer coisa inesperada volta como está e o Huma responde 500.
func mapError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("supplier not found")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == uniqueViolation && pgErr.ConstraintName == "suppliers_pkey":
			return huma.Error409Conflict("this person is already a supplier")
		case pgErr.Code == uniqueViolation:
			return huma.Error409Conflict("a registration with this document already exists")
		case pgErr.Code == foreignKeyViolation && pgErr.ConstraintName == "parties_city_id_fkey":
			return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
				Location: "body.address.cityId", Message: "city not found",
			})
		}
	}
	return err
}

func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}
