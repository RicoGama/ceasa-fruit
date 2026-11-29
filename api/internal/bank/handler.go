package bank

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// FinancialInstitution como a API devolve.
type FinancialInstitution struct {
	ISPB      string  `json:"ispb" doc:"Central Bank identifier (8 digits)"`
	Code      *string `json:"code" doc:"Bank number (e.g. 341); null when it has none"`
	ShortName string  `json:"shortName"`
	Name      string  `json:"name"`
	InCompe   bool    `json:"inCompe" doc:"Takes part in check clearing"`
	Listed    bool    `json:"listed" doc:"false = no longer in the Central Bank list (kept for old accounts and checks)"`
}

type listInput struct {
	Search          string `query:"search" maxLength:"60" doc:"Code, ISPB or part of the name"`
	IncludeUnlisted bool   `query:"includeUnlisted" doc:"Also institutions that left the list"`
	Limit           int32  `query:"limit" minimum:"1" maximum:"100" default:"20"`
}

type listOutput struct {
	Body struct {
		Items []FinancialInstitution `json:"items"`
	}
}

type getInput struct {
	ISPB string `path:"ispb" pattern:"^[0-9]{8}$"`
}

type getOutput struct{ Body FinancialInstitution }

// BankListStatus: situação da atualização automática.
type BankListStatus struct {
	LastSuccessAt *time.Time `json:"lastSuccessAt" doc:"When the list was last updated"`
	LastAttemptAt *time.Time `json:"lastAttemptAt"`
	LastError     *string    `json:"lastError" doc:"Error of the last attempt, if it failed"`
	Institutions  int32      `json:"institutions" doc:"Institutions in use (listed)"`
	Source        string     `json:"source" doc:"Where the list comes from"`
}

type syncOutput struct{ Body BankListStatus }

type handler struct {
	db     postgres.DB
	syncer *Syncer // nil: só a lista que veio na instalação
}

// Register: qualquer usuário logado consulta a lista (as telas de conta e
// de cheque precisam); atualizar na hora exige company.edit.
func Register(api huma.API, database postgres.DB, syncer *Syncer) {
	h := &handler{db: database, syncer: syncer}
	tags := []string{"Financial institutions"}

	huma.Register(api, huma.Operation{
		OperationID: "list-financial-institutions", Method: http.MethodGet, Path: "/financial-institutions",
		Summary: "Search banks and other financial institutions", Tags: tags,
	}, h.list)
	huma.Register(api, huma.Operation{
		OperationID: "get-financial-institution", Method: http.MethodGet, Path: "/financial-institutions/{ispb}",
		Summary: "One financial institution", Tags: tags,
	}, h.get)
	huma.Register(api, huma.Operation{
		OperationID: "get-financial-institutions-sync", Method: http.MethodGet, Path: "/financial-institutions-sync",
		Summary: "When the list was last updated from the Central Bank", Tags: tags,
	}, h.status)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "sync-financial-institutions", Method: http.MethodPost, Path: "/financial-institutions-sync",
		Summary: "Download the Central Bank list now", Tags: tags,
	}, auth.CompanyEdit), h.syncNow)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	var search *string
	if s := strings.TrimSpace(in.Search); s != "" {
		search = &s
	}
	out := &listOutput{}
	out.Body.Items = []FinancialInstitution{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.SearchFinancialInstitutions(ctx, db.SearchFinancialInstitutionsParams{
			Search: search, IncludeUnlisted: in.IncludeUnlisted, MaxRows: in.Limit,
		})
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, FinancialInstitution{
				ISPB: r.Ispb, Code: r.Code, ShortName: r.ShortName, Name: r.Name, InCompe: r.InCompe, Listed: r.Listed,
			})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) get(ctx context.Context, in *getInput) (*getOutput, error) {
	var out getOutput
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		r, err := tx.GetFinancialInstitution(ctx, in.ISPB)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("financial institution not found")
		}
		out.Body = FinancialInstitution{ISPB: r.Ispb, Code: r.Code, ShortName: r.ShortName, Name: r.Name, InCompe: r.InCompe, Listed: r.Listed}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (h *handler) status(ctx context.Context, _ *struct{}) (*syncOutput, error) {
	out := &syncOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		return h.fillStatus(ctx, tx, &out.Body)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) syncNow(ctx context.Context, _ *struct{}) (*syncOutput, error) {
	if h.syncer == nil {
		return nil, huma.Error422UnprocessableEntity("automatic update of the bank list is turned off on this server")
	}
	if _, err := h.syncer.SyncNow(ctx); err != nil {
		return nil, huma.Error422UnprocessableEntity("could not download the Central Bank list (no internet?)")
	}
	return h.status(ctx, nil)
}

func (h *handler) fillStatus(ctx context.Context, tx postgres.Tx, st *BankListStatus) error {
	r, err := tx.GetFinancialInstitutionsSync(ctx)
	if err != nil {
		return err
	}
	*st = BankListStatus{LastSuccessAt: r.LastSuccessAt, LastAttemptAt: r.LastAttemptAt, LastError: r.LastError,
		Institutions: r.ListedCount, Source: DefaultListURL}
	if h.syncer != nil && h.syncer.URL != "" {
		st.Source = h.syncer.URL
	}
	return nil
}
