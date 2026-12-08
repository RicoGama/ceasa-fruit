package receivable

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
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// ---------------------------------------------------------------------------
// Caixa do turno: abre com o troco, recebe, tem sangria e suprimento e fecha
// com o valor contado. Cada pessoa tem no máximo um caixa aberto, e cada
// balcão também (resposta 4.10: são dois balcões de faturamento).
// ---------------------------------------------------------------------------

// MethodTotal: quanto entrou no turno por forma de pagamento.
type MethodTotal struct {
	Method   string      `json:"method" enum:"cash,pix,card,check,boleto,transfer"`
	Quantity int32       `json:"quantity"`
	Total    money.Money `json:"total"`
}

// CashMovement: sangria ou suprimento.
type CashMovement struct {
	ID        int64       `json:"id"`
	Kind      string      `json:"kind" enum:"supply,withdrawal"`
	Amount    money.Money `json:"amount"`
	Reason    string      `json:"reason"`
	CreatedBy *string     `json:"createdBy"`
	CreatedAt time.Time   `json:"createdAt"`
}

// SessionReceipt: um recebimento do turno.
type SessionReceipt struct {
	ID                int64       `json:"id"`
	SaleID            int64       `json:"saleId"`
	SaleNumber        int64       `json:"saleNumber"`
	InstallmentNumber int16       `json:"installmentNumber"`
	Customer          *string     `json:"customer"`
	Amount            money.Money `json:"amount"`
	Method            string      `json:"method" enum:"cash,pix,card,check,boleto,transfer"`
	CreatedAt         time.Time   `json:"createdAt"`
	Reversed          bool        `json:"reversed"`
}

// CashSession: um caixa (turno).
type CashSession struct {
	ID            int64       `json:"id"`
	UserID        int64       `json:"userId"`
	UserName      string      `json:"userName"`
	RegisterID    *int64      `json:"registerId" doc:"Counter (balcão); empty on sessions opened before counters existed"`
	RegisterName  *string     `json:"registerName"`
	OpenedAt      time.Time   `json:"openedAt"`
	OpeningAmount money.Money `json:"openingAmount" doc:"Change in the drawer when opening"`
	ClosedAt      *time.Time  `json:"closedAt"`
	// Dinheiro que deve estar na gaveta: troco + recebido em dinheiro +
	// suprimentos − sangrias. Fechado: o que valia no fechamento.
	ExpectedCash  money.Money      `json:"expectedCash"`
	CountedAmount *money.Money     `json:"countedAmount"`
	Difference    *money.Money     `json:"difference" doc:"Counted − expected (negative = missing)"`
	Supplies      money.Money      `json:"supplies"`
	Withdrawals   money.Money      `json:"withdrawals"`
	ByMethod      []MethodTotal    `json:"byMethod"`
	Received      money.Money      `json:"received" doc:"Everything received in the session, all methods"`
	Notes         *string          `json:"notes"`
	Version       int32            `json:"version"`
	Movements     []CashMovement   `json:"movements"`
	Receipts      []SessionReceipt `json:"receipts"`
}

type currentOutput struct {
	Body struct {
		Session *CashSession `json:"session" doc:"The logged user's open cash session (empty = closed)"`
	}
}

type openInput struct {
	Body struct {
		OpeningAmount money.Money `json:"openingAmount" doc:"Change in the drawer"`
		RegisterID    *int64      `json:"registerId,omitempty" minimum:"1" doc:"Counter (balcão); required when there are active counters"`
		Notes         *string     `json:"notes,omitempty" maxLength:"300"`
	}
}

type sessionOutput struct{ Body CashSession }

type sessionIDInput struct {
	ID int64 `path:"id"`
}

type movementInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Kind   string      `json:"kind" enum:"supply,withdrawal"`
		Amount money.Money `json:"amount"`
		Reason string      `json:"reason" minLength:"3" maxLength:"200"`
	}
}

type closeInput struct {
	ID   int64 `path:"id"`
	Body struct {
		CountedAmount money.Money `json:"countedAmount" doc:"Cash counted in the drawer"`
		Notes         *string     `json:"notes,omitempty" maxLength:"300"`
		Version       int32       `json:"version" minimum:"1"`
	}
}

type sessionsInput struct {
	UserID int64 `query:"userId" minimum:"0"`
	Limit  int32 `query:"limit" minimum:"1" maximum:"100" default:"30"`
}

type sessionsOutput struct {
	Body struct {
		Items []CashSession `json:"items"`
	}
}

func registerCash(api huma.API, h *handler) {
	tags := []string{"Cash"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-current-cash", Method: http.MethodGet, Path: "/cash/current",
		Summary: "The logged user's open cash session", Tags: tags,
	}, auth.CashOperate), h.current)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "open-cash", Method: http.MethodPost, Path: "/cash/open",
		Summary: "Open a cash session (with the change in the drawer)", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.CashOperate), h.open)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "add-cash-movement", Method: http.MethodPost, Path: "/cash/{id}/movements",
		Summary: "Withdrawal (sangria) or supply (suprimento)", Tags: tags,
	}, auth.CashOperate), h.movement)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "close-cash", Method: http.MethodPost, Path: "/cash/{id}/close",
		Summary:     "Close a cash session with the amount counted",
		Description: "The owner closes their own; receivables.edit can close anyone's.",
		Tags:        tags,
	}, auth.CashOperate, auth.ReceivablesEdit), h.close)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-cash-sessions", Method: http.MethodGet, Path: "/cash/sessions",
		Summary: "Cash sessions, open ones first", Description: "A cash operator without receivables.view sees only their own.", Tags: tags,
	}, auth.ReceivablesView, auth.CashOperate), h.sessions)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-cash-session", Method: http.MethodGet, Path: "/cash/sessions/{id}",
		Summary: "A cash session with its receipts and movements", Tags: tags,
	}, auth.ReceivablesView, auth.CashOperate), h.session)
}

func (h *handler) current(ctx context.Context, _ *struct{}) (*currentOutput, error) {
	s, _ := auth.FromContext(ctx)
	out := &currentOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		open, err := tx.GetOpenCashSession(ctx, s.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		cs, err := loadSession(ctx, tx, open.ID, true)
		out.Body.Session = &cs
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) open(ctx context.Context, in *openInput) (*sessionOutput, error) {
	if in.Body.OpeningAmount.IsNegative() {
		return nil, fieldError("body.openingAmount", "amount cannot be negative", in.Body.OpeningAmount)
	}
	s, _ := auth.FromContext(ctx)
	reg := in.Body.RegisterID
	var out CashSession
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if reg == nil {
			n, err := tx.CountActiveCashRegisters(ctx)
			if err != nil {
				return err
			}
			if n > 0 {
				return fieldError("body.registerId", "choose the counter", nil)
			}
		} else {
			r, err := tx.GetCashRegister(ctx, *reg)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && !r.Active) {
				return fieldError("body.registerId", "counter not found or inactive", *reg)
			}
			if err != nil {
				return err
			}
		}
		id, err := tx.CreateCashSession(ctx, db.CreateCashSessionParams{UserID: s.UserID, RegisterID: reg, OpeningAmount: in.Body.OpeningAmount, Notes: trim(in.Body.Notes)})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if pgErr.ConstraintName == "cash_sessions_open_register_idx" {
				return huma.Error409Conflict("this counter already has an open cash register; close it first")
			}
			return huma.Error409Conflict("your cash register is already open")
		}
		if err != nil {
			return err
		}
		out, err = loadSession(ctx, tx, id, true)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &sessionOutput{Body: out}, nil
}

func (h *handler) movement(ctx context.Context, in *movementInput) (*sessionOutput, error) {
	b := in.Body
	if !b.Amount.IsPositive() {
		return nil, fieldError("body.amount", "amount must be positive", b.Amount)
	}
	s, _ := auth.FromContext(ctx)
	var out CashSession
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cs, err := tx.GetCashSession(ctx, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("cash session not found")
		}
		if err != nil {
			return err
		}
		if cs.UserID != s.UserID {
			return huma.Error403Forbidden("this cash register is not yours")
		}
		if cs.ClosedAt != nil {
			return huma.Error409Conflict("this cash register is closed")
		}
		if b.Kind == "withdrawal" {
			cur, err := loadSession(ctx, tx, cs.ID, false)
			if err != nil {
				return err
			}
			if b.Amount > cur.ExpectedCash {
				return fieldError("body.amount", "there is not this much cash in the drawer", b.Amount)
			}
		}
		if err := tx.CreateCashMovement(ctx, db.CreateCashMovementParams{
			SessionID: cs.ID, Kind: b.Kind, Amount: b.Amount, Reason: strings.TrimSpace(b.Reason), CreatedBy: &s.UserID,
		}); err != nil {
			return err
		}
		out, err = loadSession(ctx, tx, cs.ID, true)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &sessionOutput{Body: out}, nil
}

func (h *handler) close(ctx context.Context, in *closeInput) (*sessionOutput, error) {
	b := in.Body
	if b.CountedAmount.IsNegative() {
		return nil, fieldError("body.countedAmount", "amount cannot be negative", b.CountedAmount)
	}
	s, _ := auth.FromContext(ctx)
	var out CashSession
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cs, err := tx.GetCashSession(ctx, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return huma.Error404NotFound("cash session not found")
		}
		if err != nil {
			return err
		}
		if cs.UserID != s.UserID && !s.Can(auth.ReceivablesEdit) {
			return huma.Error403Forbidden("this cash register is not yours")
		}
		if cs.ClosedAt != nil {
			return huma.Error409Conflict("this cash register is closed")
		}
		cur, err := loadSession(ctx, tx, cs.ID, false)
		if err != nil {
			return err
		}
		n, err := tx.CloseCashSession(ctx, db.CloseCashSessionParams{
			ID: cs.ID, Version: b.Version, ExpectedAmount: &cur.ExpectedCash, CountedAmount: &b.CountedAmount, Notes: trim(b.Notes),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		out, err = loadSession(ctx, tx, cs.ID, true)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &sessionOutput{Body: out}, nil
}

func (h *handler) sessions(ctx context.Context, in *sessionsInput) (*sessionsOutput, error) {
	s, _ := auth.FromContext(ctx)
	var user *int64
	if in.UserID > 0 {
		user = &in.UserID
	}
	if !s.Can(auth.ReceivablesView) {
		user = &s.UserID
	}
	out := &sessionsOutput{}
	out.Body.Items = []CashSession{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListCashSessions(ctx, db.ListCashSessionsParams{UserID: user, MaxRows: in.Limit})
		if err != nil {
			return err
		}
		for _, r := range rows {
			cs, err := loadSession(ctx, tx, r.ID, false)
			if err != nil {
				return err
			}
			out.Body.Items = append(out.Body.Items, cs)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) session(ctx context.Context, in *sessionIDInput) (*sessionOutput, error) {
	s, _ := auth.FromContext(ctx)
	var out CashSession
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = loadSession(ctx, tx, in.ID, true)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, huma.Error404NotFound("cash session not found")
	}
	if err != nil {
		return nil, err
	}
	if out.UserID != s.UserID && !s.Can(auth.ReceivablesView) {
		return nil, huma.Error403Forbidden("this cash register is not yours")
	}
	return &sessionOutput{Body: out}, nil
}

// loadSession monta o caixa com os totais; detail traz os recebimentos e as
// movimentações uma a uma.
func loadSession(ctx context.Context, tx postgres.Tx, id int64, detail bool) (CashSession, error) {
	cs, err := tx.GetCashSession(ctx, id)
	if err != nil {
		return CashSession{}, err
	}
	out := CashSession{
		ID: cs.ID, UserID: cs.UserID, UserName: cs.UserName, RegisterID: cs.RegisterID, RegisterName: cs.RegisterName,
		OpenedAt: cs.OpenedAt, OpeningAmount: cs.OpeningAmount,
		ClosedAt: cs.ClosedAt, CountedAmount: cs.CountedAmount, Notes: cs.Notes, Version: cs.Version,
		ByMethod: []MethodTotal{}, Movements: []CashMovement{}, Receipts: []SessionReceipt{},
	}
	byMethod, err := tx.CashSessionReceiptTotals(ctx, &id)
	if err != nil {
		return CashSession{}, err
	}
	var cash money.Money
	for _, m := range byMethod {
		out.ByMethod = append(out.ByMethod, MethodTotal{Method: m.Method, Quantity: m.Quantity, Total: m.Total})
		out.Received = out.Received.Add(m.Total)
		if m.Method == "cash" {
			cash = m.Total
		}
	}
	mv, err := tx.CashSessionMovementTotals(ctx, id)
	if err != nil {
		return CashSession{}, err
	}
	out.Supplies, out.Withdrawals = mv.Supplies, mv.Withdrawals
	out.ExpectedCash = cs.OpeningAmount.Add(cash).Add(mv.Supplies).Sub(mv.Withdrawals)
	if cs.ExpectedAmount != nil {
		out.ExpectedCash = *cs.ExpectedAmount // fechado: o que valia na hora
	}
	if cs.CountedAmount != nil {
		d := cs.CountedAmount.Sub(out.ExpectedCash)
		out.Difference = &d
	}
	if !detail {
		return out, nil
	}
	moves, err := tx.ListCashMovements(ctx, id)
	if err != nil {
		return CashSession{}, err
	}
	for _, m := range moves {
		out.Movements = append(out.Movements, CashMovement{ID: m.ID, Kind: m.Kind, Amount: m.Amount, Reason: m.Reason, CreatedBy: m.CreatedByName, CreatedAt: m.CreatedAt})
	}
	recs, err := tx.ListSessionReceipts(ctx, &id)
	if err != nil {
		return CashSession{}, err
	}
	for _, r := range recs {
		sr := SessionReceipt{
			ID: r.ID, SaleID: r.SaleID, SaleNumber: r.SaleNumber, InstallmentNumber: r.InstallmentNumber,
			Amount: r.Amount, Method: r.Method, CreatedAt: r.CreatedAt, Reversed: r.ReversedAt != nil,
		}
		if r.CustomerTradeName != nil || r.CustomerLegalName != nil {
			n := deref(r.CustomerLegalName)
			if r.CustomerTradeName != nil && *r.CustomerTradeName != "" {
				n = *r.CustomerTradeName
			}
			sr.Customer = &n
		}
		out.Receipts = append(out.Receipts, sr)
	}
	return out, nil
}
