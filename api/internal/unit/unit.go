// Package unit cuida dos boxes (unidades) da empresa na CEASA. O sistema roda
// num servidor só (no box principal); cada box tem os seus locais de estoque,
// balcões e vendas. Com um box só, tudo funciona como antes.
package unit

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// Unit: um box.
type Unit struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name" example:"Box principal"`
	IsMain    bool      `json:"isMain" doc:"The main box (where the server is)"`
	Notes     *string   `json:"notes"`
	Active    bool      `json:"active"`
	Locations int32     `json:"locations" doc:"Active stock locations in this box"`
	Lots      int32     `json:"lots" doc:"Lots with balance in this box"`
	Version   int32     `json:"version"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Fields: o que se cadastra e altera.
type Fields struct {
	Name  string  `json:"name" minLength:"2" maxLength:"60"`
	Notes *string `json:"notes,omitempty" maxLength:"500"`
}

// Resolve limpa os textos.
func (f *Fields) Resolve(huma.Context) []error {
	f.Name = strings.TrimSpace(f.Name)
	if f.Notes != nil {
		if n := strings.TrimSpace(*f.Notes); n == "" {
			f.Notes = nil
		} else {
			f.Notes = &n
		}
	}
	if len(f.Name) < 2 {
		return []error{&huma.ErrorDetail{Location: "body.name", Message: "expected length >= 2", Value: f.Name}}
	}
	return nil
}

type listInput struct {
	IncludeInactive bool `query:"includeInactive"`
}

type listOutput struct {
	Body struct {
		Items []Unit `json:"items"`
	}
}

type createInput struct{ Body Fields }

type updateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Fields
		IsMain  bool  `json:"isMain"`
		Active  bool  `json:"active"`
		Version int32 `json:"version" minimum:"1"`
	}
}

type unitOutput struct{ Body Unit }

// Erros de regra.
var (
	errMainRequired = huma.Error422UnprocessableEntity("there must always be a main box: mark another one as main first")
	errMainInactive = huma.Error422UnprocessableEntity("the main box cannot be deactivated: mark another one as main first")
	// ErrUnknown: o box pedido não existe ou está desativado.
	ErrUnknown = errors.New("box not found or inactive")
)

type handler struct{ db postgres.DB }

// Register: todos veem os boxes (as telas escolhem um); cadastrar e alterar
// exige stock_locations.edit (quem cuida dos locais de estoque).
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Boxes"}
	huma.Register(api, huma.Operation{
		OperationID: "list-units", Method: http.MethodGet, Path: "/units",
		Summary: "The company's boxes at CEASA, the main one first", Tags: tags,
	}, h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-unit", Method: http.MethodPost, Path: "/units",
		Summary:     "Add a box",
		Description: "The box is created with its own stock location (its default).",
		Tags:        tags, DefaultStatus: http.StatusCreated,
	}, auth.StockLocationsEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-unit", Method: http.MethodPut, Path: "/units/{id}",
		Summary:     "Rename, mark as main or deactivate a box",
		Description: "Deactivating needs the box empty: no lot with balance, no sale in progress, no cash session open.",
		Tags:        tags,
	}, auth.StockLocationsEdit), h.update)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	out := &listOutput{}
	out.Body.Items = []Unit{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListUnits(ctx, in.IncludeInactive)
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, Unit{ID: r.ID, Name: r.Name, IsMain: r.IsMain, Notes: r.Notes, Active: r.Active,
				Locations: r.Locations, Lots: r.Lots, Version: r.Version, UpdatedAt: r.UpdatedAt})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*unitOutput, error) {
	var out Unit
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := tx.LockUnits(ctx); err != nil {
			return err
		}
		u, err := tx.CreateUnit(ctx, db.CreateUnitParams{Name: in.Body.Name, Notes: in.Body.Notes})
		if err != nil {
			return err
		}
		// Todo box nasce com um local: ele mesmo (o padrão dele).
		if _, err := tx.CreateStockLocation(ctx, db.CreateStockLocationParams{
			UnitID: u.ID, Name: "Box", Kind: "box", IsDefault: true,
		}); err != nil {
			return err
		}
		out, err = load(ctx, tx, u.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &unitOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *updateInput) (*unitOutput, error) {
	b := in.Body
	var out Unit
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := tx.LockUnits(ctx); err != nil {
			return err
		}
		cur, err := tx.GetUnit(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.Version != b.Version {
			return postgres.StaleError()
		}
		if cur.IsMain && !b.IsMain {
			return errMainRequired
		}
		if b.IsMain && !b.Active {
			return errMainInactive
		}
		if cur.Active && !b.Active {
			busy, err := tx.UnitBusy(ctx, in.ID)
			if err != nil {
				return err
			}
			switch {
			case busy.Lots > 0:
				return huma.Error409Conflict("the box still has stock: transfer or write off its lots first")
			case busy.OpenSales > 0:
				return huma.Error409Conflict("the box has sales in progress: deliver or cancel them first")
			case busy.OpenCash > 0:
				return huma.Error409Conflict("the box has a cash session open: close it first")
			case busy.OpenTransfers > 0:
				return huma.Error409Conflict("the box has transfers in transit: receive or cancel them first")
			}
			if err := tx.DeactivateUnitRegisters(ctx, in.ID); err != nil {
				return err
			}
			if err := tx.DeactivateUnitLocations(ctx, in.ID); err != nil {
				return err
			}
		}
		if b.IsMain && !cur.IsMain {
			if err := tx.ClearMainUnit(ctx, in.ID); err != nil {
				return err
			}
		}
		if _, err := tx.UpdateUnit(ctx, db.UpdateUnitParams{ID: in.ID, Version: b.Version, Name: b.Name, Notes: b.Notes,
			IsMain: b.IsMain, Active: b.Active}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return postgres.StaleError()
			}
			return err
		}
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &unitOutput{Body: out}, nil
}

func load(ctx context.Context, tx postgres.Tx, id int64) (Unit, error) {
	rows, err := tx.ListUnits(ctx, true)
	if err != nil {
		return Unit{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return Unit{ID: r.ID, Name: r.Name, IsMain: r.IsMain, Notes: r.Notes, Active: r.Active, Locations: r.Locations,
				Lots: r.Lots, Version: r.Version, UpdatedAt: r.UpdatedAt}, nil
		}
	}
	return Unit{}, pgx.ErrNoRows
}

// Resolve: o box de uma operação. requested (o que a tela mandou) tem de
// existir e estar ativo; sem ele, vale o box de trabalho de quem está logado
// e, sem esse, o principal.
func Resolve(ctx context.Context, tx postgres.Tx, requested *int64) (int64, error) {
	if requested != nil && *requested > 0 {
		u, err := tx.GetUnit(ctx, *requested)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !u.Active) {
			return 0, ErrUnknown
		}
		return u.ID, err
	}
	if s, ok := auth.FromContext(ctx); ok && s.UnitID != nil {
		if u, err := tx.GetUnit(ctx, *s.UnitID); err == nil && u.Active {
			return u.ID, nil
		}
	}
	m, err := tx.GetMainUnit(ctx)
	return m.ID, err
}

// FieldError: a resposta 422 para um box desconhecido.
func FieldError(location string, v any) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: ErrUnknown.Error(), Value: v})
}

func mapError(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return huma.Error404NotFound("box not found")
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "units_name_idx":
		return huma.Error409Conflict("a box with this name already exists")
	}
	return err
}
