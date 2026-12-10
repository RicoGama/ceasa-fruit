// Package stocklocation cuida dos locais de estoque: o box, as câmaras frias,
// um depósito. Cada lote vai estar num local, e cada câmara tem a faixa de
// temperatura em que deve trabalhar (o monitoramento avisa quando sair dela).
package stocklocation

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
	"github.com/RicoGama/ceasa-fruit/api/internal/temperature"
	"github.com/RicoGama/ceasa-fruit/api/internal/unit"
)

// StockLocation como a API devolve.
type StockLocation struct {
	ID        int64                `json:"id"`
	UnitID    int64                `json:"unitId" doc:"The box this location belongs to"`
	Name      string               `json:"name" example:"Câmara 1"`
	Kind      string               `json:"kind" enum:"box,cold_room,warehouse,other"`
	MinTemp   *temperature.Celsius `json:"minTemp" doc:"Cold room: lowest working temperature (°C)"`
	MaxTemp   *temperature.Celsius `json:"maxTemp" doc:"Cold room: highest working temperature (°C)"`
	IsDefault bool                 `json:"isDefault" doc:"Where goods go when nobody chooses"`
	Notes     *string              `json:"notes"`
	Active    bool                 `json:"active"`
	Version   int32                `json:"version"`
	UpdatedAt time.Time            `json:"updatedAt"`
}

func fromDB(l db.StockLocation) StockLocation {
	return StockLocation{
		ID: l.ID, UnitID: l.UnitID, Name: l.Name, Kind: l.Kind, MinTemp: l.MinTemp, MaxTemp: l.MaxTemp,
		IsDefault: l.IsDefault, Notes: l.Notes, Active: l.Active, Version: l.Version, UpdatedAt: l.UpdatedAt,
	}
}

// LocationFields: o que se cadastra e altera.
type LocationFields struct {
	UnitID    int64                `json:"unitId,omitempty" minimum:"0" doc:"The box (empty = the main box)"`
	Name      string               `json:"name" minLength:"2" maxLength:"60"`
	Kind      string               `json:"kind" enum:"box,cold_room,warehouse,other"`
	MinTemp   *temperature.Celsius `json:"minTemp,omitempty" doc:"Cold room only"`
	MaxTemp   *temperature.Celsius `json:"maxTemp,omitempty" doc:"Cold room only"`
	IsDefault bool                 `json:"isDefault,omitempty"`
	Notes     *string              `json:"notes,omitempty" maxLength:"500"`
}

// Resolve limpa e confere o que as tags não expressam.
func (f *LocationFields) Resolve(huma.Context) []error {
	f.Name = strings.TrimSpace(f.Name)
	if f.Notes != nil {
		if n := strings.TrimSpace(*f.Notes); n == "" {
			f.Notes = nil
		} else {
			f.Notes = &n
		}
	}
	var errs []error
	if len(f.Name) < 2 {
		errs = append(errs, &huma.ErrorDetail{Location: "body.name", Message: "expected length >= 2", Value: f.Name})
	}
	if f.Kind != "cold_room" {
		// Só câmara fria tem faixa de temperatura.
		f.MinTemp, f.MaxTemp = nil, nil
	}
	if f.MinTemp != nil && f.MaxTemp != nil && *f.MinTemp >= *f.MaxTemp {
		errs = append(errs, &huma.ErrorDetail{Location: "body.maxTemp", Message: "highest temperature must be above the lowest"})
	}
	return errs
}

type createInput struct {
	Body LocationFields
}

type updateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		LocationFields
		Active  bool  `json:"active"`
		Version int32 `json:"version" minimum:"1"`
	}
}

type idInput struct {
	ID int64 `path:"id"`
}

type listInput struct {
	IncludeInactive bool  `query:"includeInactive"`
	UnitID          int64 `query:"unitId" minimum:"0" doc:"Only this box (empty = all)"`
}

type listOutput struct {
	Body struct {
		Items []StockLocation `json:"items"`
	}
}

type locationOutput struct{ Body StockLocation }

// Erros de regra.
var (
	errDefaultRequired = huma.Error422UnprocessableEntity("there must always be a default location: mark another one as default first")
	errHasStock        = huma.Error409Conflict("the location has stock: move its lots before changing its box")
	errDefaultInactive = huma.Error422UnprocessableEntity("the default location cannot be deactivated: mark another one as default first")
)

type handler struct{ db postgres.DB }

// Register: todos veem os locais (entrada e saída de mercadoria vão escolher
// um); cadastrar e alterar exige stock_locations.edit.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Stock locations"}

	huma.Register(api, huma.Operation{
		OperationID: "list-stock-locations", Method: http.MethodGet, Path: "/stock-locations",
		Summary: "List stock locations (box, cold rooms...)", Tags: tags,
	}, h.list)
	huma.Register(api, huma.Operation{
		OperationID: "get-stock-location", Method: http.MethodGet, Path: "/stock-locations/{id}",
		Summary: "One stock location", Tags: tags,
	}, h.get)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-stock-location", Method: http.MethodPost, Path: "/stock-locations",
		Summary: "Create a stock location", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.StockLocationsEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-stock-location", Method: http.MethodPut, Path: "/stock-locations/{id}",
		Summary: "Update a stock location", Tags: tags,
	}, auth.StockLocationsEdit), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "deactivate-stock-location", Method: http.MethodDelete, Path: "/stock-locations/{id}",
		Summary: "Deactivate a stock location", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, auth.StockLocationsEdit), h.deactivate)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	out := &listOutput{}
	out.Body.Items = []StockLocation{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var u *int64
		if in.UnitID > 0 {
			u = &in.UnitID
		}
		rows, err := tx.ListStockLocations(ctx, db.ListStockLocationsParams{IncludeInactive: in.IncludeInactive, UnitID: u})
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, fromDB(r))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) get(ctx context.Context, in *idInput) (*locationOutput, error) {
	var out StockLocation
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		l, err := tx.GetStockLocation(ctx, in.ID)
		out = fromDB(l)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &locationOutput{Body: out}, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*locationOutput, error) {
	f := in.Body
	var out StockLocation
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := tx.LockStockLocations(ctx); err != nil {
			return err
		}
		unitID, err := unit.Resolve(ctx, tx, &f.UnitID)
		if err != nil {
			return unitError(err, f.UnitID)
		}
		if f.IsDefault {
			// O novo passa a ser o padrão do box: o antigo deixa de ser.
			if err := tx.ClearDefaultStockLocation(ctx, db.ClearDefaultStockLocationParams{UnitID: unitID, KeepID: 0}); err != nil {
				return err
			}
		}
		l, err := tx.CreateStockLocation(ctx, db.CreateStockLocationParams{
			UnitID: unitID, Name: f.Name, Kind: f.Kind, MinTemp: f.MinTemp, MaxTemp: f.MaxTemp, IsDefault: f.IsDefault, Notes: f.Notes,
		})
		out = fromDB(l)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &locationOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *updateInput) (*locationOutput, error) {
	b := in.Body
	var out StockLocation
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := tx.LockStockLocations(ctx); err != nil {
			return err
		}
		cur, err := tx.GetStockLocation(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.Version != b.Version {
			return postgres.StaleError()
		}
		unitID := cur.UnitID
		if b.UnitID > 0 && b.UnitID != cur.UnitID {
			// Trocar o local de box: só vazio (mercadoria muda de box por transferência).
			if unitID, err = unit.Resolve(ctx, tx, &b.UnitID); err != nil {
				return unitError(err, b.UnitID)
			}
			if cur.IsDefault {
				return errDefaultRequired
			}
			has, err := tx.LocationHasStock(ctx, in.ID)
			if err != nil {
				return err
			}
			if has {
				return errHasStock
			}
		}
		// Sempre há um padrão por box: ele só deixa de ser quando outro é marcado.
		if cur.IsDefault && !b.IsDefault {
			return errDefaultRequired
		}
		if b.IsDefault && !b.Active {
			return errDefaultInactive
		}
		if b.IsDefault && !cur.IsDefault {
			if err := tx.ClearDefaultStockLocation(ctx, db.ClearDefaultStockLocationParams{UnitID: unitID, KeepID: in.ID}); err != nil {
				return err
			}
		}
		l, err := tx.UpdateStockLocation(ctx, db.UpdateStockLocationParams{
			ID: in.ID, Version: b.Version, UnitID: unitID, Name: b.Name, Kind: b.Kind, MinTemp: b.MinTemp, MaxTemp: b.MaxTemp,
			IsDefault: b.IsDefault, Notes: b.Notes, Active: b.Active,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return postgres.StaleError()
		}
		out = fromDB(l)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &locationOutput{Body: out}, nil
}

func (h *handler) deactivate(ctx context.Context, in *idInput) (*struct{}, error) {
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := tx.LockStockLocations(ctx); err != nil {
			return err
		}
		cur, err := tx.GetStockLocation(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.IsDefault {
			return errDefaultInactive
		}
		_, err = tx.DeactivateStockLocation(ctx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return nil, nil
}

func unitError(err error, v any) error {
	if errors.Is(err, unit.ErrUnknown) {
		return unit.FieldError("body.unitId", v)
	}
	return err
}

func mapError(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return huma.Error404NotFound("stock location not found")
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "stock_locations_name_idx":
		return huma.Error409Conflict("a location with this name already exists")
	}
	return err
}
