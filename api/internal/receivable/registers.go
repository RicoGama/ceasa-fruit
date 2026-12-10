package receivable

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
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/unit"
)

// CashRegister: um balcão de faturamento.
type CashRegister struct {
	ID            int64   `json:"id"`
	UnitID        int64   `json:"unitId" doc:"The box this counter is in"`
	UnitName      string  `json:"unitName"`
	Name          string  `json:"name"`
	Active        bool    `json:"active"`
	OpenSessionID *int64  `json:"openSessionId" doc:"The cash session open on this counter (empty = free)"`
	OpenUserName  *string `json:"openUserName" doc:"Who has the cash session open"`
	Version       int32   `json:"version"`
}

type registersInput struct {
	All bool `query:"all" doc:"Include inactive counters"`
}

type registersOutput struct {
	Body struct {
		Items []CashRegister `json:"items"`
	}
}

type registerOutput struct{ Body CashRegister }

type createRegisterInput struct {
	Body struct {
		UnitID int64  `json:"unitId,omitempty" minimum:"0" doc:"The box (empty = the main box)"`
		Name   string `json:"name" minLength:"1" maxLength:"60"`
	}
}

type updateRegisterInput struct {
	ID   int64 `path:"id"`
	Body struct {
		UnitID  int64  `json:"unitId,omitempty" minimum:"0" doc:"The box (empty = keep)"`
		Name    string `json:"name" minLength:"1" maxLength:"60"`
		Active  bool   `json:"active"`
		Version int32  `json:"version" minimum:"1"`
	}
}

func registerRegisters(api huma.API, h *handler) {
	tags := []string{"Cash"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-cash-registers", Method: http.MethodGet, Path: "/cash/registers",
		Summary: "Counters (balcões) and who has a cash session open on each", Tags: tags,
	}, auth.CashOperate, auth.ReceivablesView), h.registers)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-cash-register", Method: http.MethodPost, Path: "/cash/registers",
		Summary: "Add a counter", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.ReceivablesEdit), h.createRegister)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-cash-register", Method: http.MethodPut, Path: "/cash/registers/{id}",
		Summary: "Rename or deactivate a counter", Tags: tags,
	}, auth.ReceivablesEdit), h.updateRegister)
}

func (h *handler) registers(ctx context.Context, in *registersInput) (*registersOutput, error) {
	out := &registersOutput{}
	out.Body.Items = []CashRegister{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListCashRegisters(ctx, !in.All)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, CashRegister{
				ID: r.ID, UnitID: r.UnitID, UnitName: r.UnitName, Name: r.Name, Active: r.Active, OpenSessionID: r.OpenSessionID, OpenUserName: r.OpenUserName, Version: r.Version,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) createRegister(ctx context.Context, in *createRegisterInput) (*registerOutput, error) {
	name := strings.TrimSpace(in.Body.Name)
	if name == "" {
		return nil, fieldError("body.name", "inform the name", in.Body.Name)
	}
	var out CashRegister
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		unitID, err := unit.Resolve(ctx, tx, &in.Body.UnitID)
		if err != nil {
			if errors.Is(err, unit.ErrUnknown) {
				return unit.FieldError("body.unitId", in.Body.UnitID)
			}
			return err
		}
		id, err := tx.CreateCashRegister(ctx, db.CreateCashRegisterParams{UnitID: unitID, Name: name})
		if err != nil {
			return registerErr(err, name)
		}
		out, err = loadRegister(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &registerOutput{Body: out}, nil
}

func (h *handler) updateRegister(ctx context.Context, in *updateRegisterInput) (*registerOutput, error) {
	b := in.Body
	name := strings.TrimSpace(b.Name)
	if name == "" {
		return nil, fieldError("body.name", "inform the name", b.Name)
	}
	var out CashRegister
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cur, err := loadRegister(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		if !b.Active && cur.OpenSessionID != nil {
			return huma.Error409Conflict("this counter has an open cash register; close it first")
		}
		unitID := cur.UnitID
		if b.UnitID > 0 && b.UnitID != cur.UnitID {
			if cur.OpenSessionID != nil {
				return huma.Error409Conflict("this counter has an open cash register; close it first")
			}
			if unitID, err = unit.Resolve(ctx, tx, &b.UnitID); err != nil {
				if errors.Is(err, unit.ErrUnknown) {
					return unit.FieldError("body.unitId", b.UnitID)
				}
				return err
			}
		}
		n, err := tx.UpdateCashRegister(ctx, db.UpdateCashRegisterParams{ID: in.ID, UnitID: unitID, Name: name, Active: b.Active, Version: b.Version})
		if err != nil {
			return registerErr(err, name)
		}
		if n == 0 {
			return huma.Error409Conflict("the counter was changed by someone else; reload")
		}
		out, err = loadRegister(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &registerOutput{Body: out}, nil
}

func loadRegister(ctx context.Context, tx postgres.Tx, id int64) (CashRegister, error) {
	rows, err := tx.ListCashRegisters(ctx, false)
	if err != nil {
		return CashRegister{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return CashRegister{ID: r.ID, UnitID: r.UnitID, UnitName: r.UnitName, Name: r.Name, Active: r.Active, OpenSessionID: r.OpenSessionID, OpenUserName: r.OpenUserName, Version: r.Version}, nil
		}
	}
	return CashRegister{}, huma.Error404NotFound("counter not found")
}

func registerErr(err error, name string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fieldError("body.name", "there is already a counter with this name", name)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("counter not found")
	}
	return err
}
