// Package pallet cuida do controle de pallets (resposta 1.12 do box: hoje
// numa planilha do líder da logística). Pallet que sai com o cliente e volta,
// e pallet que vem do fornecedor e é devolvido. O saldo de cada um é a soma
// das movimentações não canceladas.
package pallet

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
	"github.com/RicoGama/ceasa-fruit/api/internal/price"
)

// Tipos de movimentação.
const (
	Lent      = "lent"       // saiu com o cliente
	Returned  = "returned"   // voltou do cliente
	Received  = "received"   // veio do fornecedor
	GivenBack = "given_back" // devolvemos ao fornecedor
)

// PalletBalance: o saldo de um cliente ou fornecedor.
type PalletBalance struct {
	PartyID        int64  `json:"partyId"`
	PartyName      string `json:"partyName"`
	WithCustomer   int32  `json:"withCustomer" doc:"Our pallets that are with the customer"`
	OwedSupplier   int32  `json:"owedSupplier" doc:"Pallets we owe the supplier"`
	LastMovementOn string `json:"lastMovementOn" format:"date"`
}

// PalletMovement: uma movimentação.
type PalletMovement struct {
	ID           int64      `json:"id"`
	PartyID      int64      `json:"partyId"`
	PartyName    string     `json:"partyName"`
	Kind         string     `json:"kind" enum:"lent,returned,received,given_back"`
	Quantity     int32      `json:"quantity"`
	OccurredOn   string     `json:"occurredOn" format:"date"`
	SaleID       *int64     `json:"saleId"`
	SaleNumber   *int64     `json:"saleNumber"`
	Notes        *string    `json:"notes"`
	CreatedBy    *string    `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	CancelledAt  *time.Time `json:"cancelledAt"`
	CancelledBy  *string    `json:"cancelledBy"`
	CancelReason *string    `json:"cancelReason"`
}

type balancesInput struct {
	PartyID int64 `query:"partyId" minimum:"0" doc:"Only this customer or supplier"`
}

type balancesOutput struct {
	Body struct {
		Items        []PalletBalance `json:"items"`
		WithCustomer int32           `json:"withCustomers" doc:"Total of our pallets with customers"`
		OwedSupplier int32           `json:"owedSuppliers" doc:"Total we owe suppliers"`
	}
}

type movementsInput struct {
	PartyID int64 `query:"partyId" minimum:"0"`
	SaleID  int64 `query:"saleId" minimum:"0"`
	Limit   int32 `query:"limit" minimum:"1" maximum:"500" default:"100"`
}

type movementsOutput struct {
	Body struct {
		Items []PalletMovement `json:"items"`
	}
}

type createInput struct {
	Body struct {
		PartyID    int64   `json:"partyId,omitempty" minimum:"0" doc:"Customer (lent, returned) or supplier (received, given_back); with saleId it can be left empty"`
		Kind       string  `json:"kind" enum:"lent,returned,received,given_back"`
		Quantity   int32   `json:"quantity" minimum:"1" maximum:"10000"`
		OccurredOn string  `json:"occurredOn,omitempty" format:"date" doc:"Empty = today"`
		SaleID     *int64  `json:"saleId,omitempty" minimum:"1" doc:"The sale the pallets went with (lent/returned)"`
		Notes      *string `json:"notes,omitempty" maxLength:"300"`
	}
}

type cancelInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason string `json:"reason" minLength:"3" maxLength:"300"`
	}
}

type movementOutput struct{ Body PalletMovement }

type handler struct{ db postgres.DB }

// Register: ver é stock.view; lançar e cancelar, stock.edit (conferente,
// gerente: quem cuida da expedição).
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Pallets"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-pallet-balances", Method: http.MethodGet, Path: "/pallets/balances",
		Summary: "Pallet balance of each customer and supplier", Tags: tags,
	}, auth.StockView), h.balances)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-pallet-movements", Method: http.MethodGet, Path: "/pallets/movements",
		Summary: "Pallet movements, newest first (cancelled ones included)", Tags: tags,
	}, auth.StockView, auth.SalesView), h.movements)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-pallet-movement", Method: http.MethodPost, Path: "/pallets/movements",
		Summary: "Record pallets going out with a customer, coming back, or from/to a supplier", Tags: tags,
		DefaultStatus: http.StatusCreated,
	}, auth.StockEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "cancel-pallet-movement", Method: http.MethodPost, Path: "/pallets/movements/{id}/cancel",
		Summary: "Cancel a wrong movement (it is never deleted)", Tags: tags,
	}, auth.StockEdit), h.cancel)
}

func (h *handler) balances(ctx context.Context, in *balancesInput) (*balancesOutput, error) {
	out := &balancesOutput{}
	out.Body.Items = []PalletBalance{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.PalletBalances(ctx, optional(in.PartyID))
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.WithCustomer == 0 && r.OwedSupplier == 0 && in.PartyID == 0 {
				continue // zerado: some da lista (o histórico continua)
			}
			out.Body.Items = append(out.Body.Items, PalletBalance{
				PartyID: r.PartyID, PartyName: r.PartyName, WithCustomer: r.WithCustomer, OwedSupplier: r.OwedSupplier,
				LastMovementOn: r.LastMovementOn.Format(time.DateOnly),
			})
			out.Body.WithCustomer += r.WithCustomer
			out.Body.OwedSupplier += r.OwedSupplier
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) movements(ctx context.Context, in *movementsInput) (*movementsOutput, error) {
	out := &movementsOutput{}
	out.Body.Items = []PalletMovement{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListPalletMovements(ctx, db.ListPalletMovementsParams{PartyID: optional(in.PartyID), SaleID: optional(in.SaleID), MaxRows: in.Limit})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, PalletMovement{
				ID: r.ID, PartyID: r.PartyID, PartyName: r.PartyName, Kind: r.Kind, Quantity: r.Quantity,
				OccurredOn: r.OccurredOn.Format(time.DateOnly), SaleID: r.SaleID, SaleNumber: r.SaleNumber, Notes: r.Notes,
				CreatedBy: r.CreatedByName, CreatedAt: r.CreatedAt, CancelledAt: r.CancelledAt, CancelledBy: r.CancelledByName,
				CancelReason: r.CancelReason,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*movementOutput, error) {
	b := in.Body
	today := price.Today()
	on := today
	if b.OccurredOn != "" {
		d, err := time.Parse(time.DateOnly, b.OccurredOn)
		if err != nil {
			return nil, fieldError("body.occurredOn", "invalid date", b.OccurredOn)
		}
		on = d
	}
	if on.After(today) {
		return nil, fieldError("body.occurredOn", "date cannot be in the future", b.OccurredOn)
	}
	customerKind := b.Kind == Lent || b.Kind == Returned
	if b.SaleID != nil && !customerKind {
		return nil, fieldError("body.saleId", "only pallets of a customer go with a sale", *b.SaleID)
	}
	var notes *string
	if b.Notes != nil {
		if n := strings.TrimSpace(*b.Notes); n != "" {
			notes = &n
		}
	}
	var out PalletMovement
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		party := b.PartyID
		if b.SaleID != nil {
			s, err := tx.GetSaleForPallets(ctx, *b.SaleID)
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldError("body.saleId", "sale not found", *b.SaleID)
			}
			if err != nil {
				return err
			}
			if s.CustomerID == nil {
				return fieldError("body.saleId", "the sale has no customer", *b.SaleID)
			}
			if party != 0 && party != *s.CustomerID {
				return fieldError("body.partyId", "the sale is of another customer", party)
			}
			party = *s.CustomerID
		}
		if party == 0 {
			return fieldError("body.partyId", "choose the customer or supplier", nil)
		}
		roles, err := tx.PalletPartyRoles(ctx, party)
		if err != nil {
			return err
		}
		if customerKind && !roles.IsCustomer {
			return fieldError("body.partyId", "this is not a customer", party)
		}
		if !customerKind && !roles.IsSupplier {
			return fieldError("body.partyId", "this is not a supplier", party)
		}
		id, err := tx.CreatePalletMovement(ctx, db.CreatePalletMovementParams{
			PartyID: party, Kind: b.Kind, Quantity: b.Quantity, OccurredOn: on, SaleID: b.SaleID, Notes: notes, CreatedBy: actor(ctx),
		})
		if err != nil {
			return err
		}
		out, err = load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &movementOutput{Body: out}, nil
}

func (h *handler) cancel(ctx context.Context, in *cancelInput) (*movementOutput, error) {
	reason := strings.TrimSpace(in.Body.Reason)
	if len(reason) < 3 {
		return nil, fieldError("body.reason", "say why", in.Body.Reason)
	}
	var out PalletMovement
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.CancelPalletMovement(ctx, db.CancelPalletMovementParams{ID: in.ID, CancelReason: &reason, CancelledBy: actor(ctx)})
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := load(ctx, tx, in.ID); err != nil {
				return err
			}
			return huma.Error409Conflict("this movement was already cancelled")
		}
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &movementOutput{Body: out}, nil
}

func load(ctx context.Context, tx postgres.Tx, id int64) (PalletMovement, error) {
	r, err := tx.GetPalletMovement(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return PalletMovement{}, huma.Error404NotFound("movement not found")
	}
	if err != nil {
		return PalletMovement{}, err
	}
	return PalletMovement{
		ID: r.ID, PartyID: r.PartyID, PartyName: r.PartyName, Kind: r.Kind, Quantity: r.Quantity,
		OccurredOn: r.OccurredOn.Format(time.DateOnly), SaleID: r.SaleID, SaleNumber: r.SaleNumber, Notes: r.Notes,
		CreatedBy: r.CreatedByName, CreatedAt: r.CreatedAt, CancelledAt: r.CancelledAt, CancelledBy: r.CancelledByName,
		CancelReason: r.CancelReason,
	}, nil
}

func optional(id int64) *int64 {
	if id <= 0 {
		return nil
	}
	return &id
}

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}

func fieldError(location, msg string, v any) error {
	return huma.Error422UnprocessableEntity(msg, &huma.ErrorDetail{Location: location, Message: msg, Value: v})
}
