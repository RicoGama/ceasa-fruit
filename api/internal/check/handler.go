package check

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/document"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// ---------------------------------------------------------------------------
// Tipos da API
// ---------------------------------------------------------------------------

// BankRef: o banco do cheque.
type BankRef struct {
	ISPB      string  `json:"ispb"`
	Code      *string `json:"code"`
	ShortName string  `json:"shortName"`
}

// PartyRef: o cliente que deu o cheque, ou o fornecedor que recebeu.
type PartyRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Check como a API devolve.
type Check struct {
	ID               int64       `json:"id"`
	Direction        string      `json:"direction" enum:"received,issued"`
	Bank             BankRef     `json:"bank"`
	Branch           string      `json:"branch"`
	Account          string      `json:"account"`
	Number           string      `json:"number"`
	Amount           money.Money `json:"amount"`
	IssueDate        string      `json:"issueDate" format:"date"`
	GoodFor          string      `json:"goodFor" format:"date" doc:"\"Bom para\" date"`
	IssuerName       string      `json:"issuerName"`
	IssuerDocument   *string     `json:"issuerDocument"`
	Party            *PartyRef   `json:"party" doc:"Received: who gave it (customer). Issued: who it was paid to (supplier)"`
	CompanyAccountID *int64      `json:"companyAccountId"`
	Status           string      `json:"status" enum:"in_hand,deposited,cleared,returned,passed_on,redeemed,cancelled,issued"`
	ReturnsCount     int         `json:"returnsCount"`
	Notes            *string     `json:"notes"`
	Version          int32       `json:"version"`
	UpdatedAt        time.Time   `json:"updatedAt"`
}

// Movement: um passo do cheque.
type Movement struct {
	ID             int64     `json:"id"`
	Kind           string    `json:"kind" enum:"register,deposit,clear,return,pass_on,redeem,cancel"`
	OccurredOn     string    `json:"occurredOn" format:"date"`
	CompanyAccount *string   `json:"companyAccount" doc:"Account where it was deposited, as text"`
	Party          *PartyRef `json:"party" doc:"Pass on: the supplier"`
	ReturnReason   *string   `json:"returnReason"`
	Notes          *string   `json:"notes"`
	CreatedBy      *string   `json:"createdBy"`
	CreatedAt      time.Time `json:"createdAt"`
}

// CheckDetail: o cheque, o caminho dele e o que pode acontecer agora.
type CheckDetail struct {
	Check
	Movements []Movement `json:"movements"`
	Actions   []string   `json:"actions" doc:"Movements allowed now"`
	Editable  bool       `json:"editable" doc:"Data can still be fixed (no movement after registering)"`
}

// StatusTotal: quantos e quanto em cada situação.
type StatusTotal struct {
	Status   string      `json:"status"`
	Quantity int32       `json:"quantity"`
	Total    money.Money `json:"total"`
}

// CompanyAccountOption: conta da empresa, para depositar ou emitir.
type CompanyAccountOption struct {
	ID        int64  `json:"id"`
	Label     string `json:"label" example:"341 · ag. 0910 · cc 12345-1 (Cobrança)"`
	IsDefault bool   `json:"isDefault"`
}

// ---------------------------------------------------------------------------
// Entradas
// ---------------------------------------------------------------------------

var (
	digitsRe  = regexp.MustCompile(`^[0-9]+$`)
	accountRe = regexp.MustCompile(`^[0-9]{1,20}(-[0-9X]{1,2})?$`)
)

// CheckFields: os dados do cheque (cadastrar e corrigir).
type CheckFields struct {
	ISPB             string      `json:"ispb" pattern:"^[0-9]{8}$" doc:"Bank (GET /financial-institutions)"`
	Branch           string      `json:"branch" maxLength:"10"`
	Account          string      `json:"account" maxLength:"25" doc:"Account with check digit, e.g. 12345-6"`
	Number           string      `json:"number" maxLength:"12" doc:"Check number"`
	Amount           money.Money `json:"amount"`
	IssueDate        string      `json:"issueDate" format:"date"`
	GoodFor          string      `json:"goodFor,omitempty" format:"date" doc:"\"Bom para\"; empty = issue date"`
	IssuerName       string      `json:"issuerName,omitempty" maxLength:"150" doc:"Account holder; issued checks: empty = the company"`
	IssuerDocument   *string     `json:"issuerDocument,omitempty" maxLength:"18"`
	PartyID          *int64      `json:"partyId,omitempty" minimum:"1"`
	CompanyAccountID *int64      `json:"companyAccountId,omitempty" minimum:"1" doc:"Issued checks: the company account"`
	Notes            *string     `json:"notes,omitempty" maxLength:"500"`

	issued, goodFor time.Time
}

// Resolve limpa e confere o que as tags não expressam. prefix é onde os
// campos estão na entrada ("body", ou "body.check" quando o cheque vem dentro
// de um recebimento), para o erro apontar o campo certo.
func (f *CheckFields) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	var errs []error
	fail := func(field, msg string, v any) {
		errs = append(errs, &huma.ErrorDetail{Location: prefix.With(field), Message: msg, Value: v})
	}
	f.Branch = strings.TrimLeft(strings.TrimSpace(f.Branch), " ")
	f.Number = strings.TrimSpace(f.Number)
	f.Account = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(f.Account), " ", ""))
	f.IssuerName = strings.TrimSpace(f.IssuerName)
	if !digitsRe.MatchString(f.Branch) || len(f.Branch) > 5 {
		fail("branch", "invalid branch", f.Branch)
	}
	if !accountRe.MatchString(f.Account) {
		fail("account", "invalid account number", f.Account)
	}
	if !digitsRe.MatchString(f.Number) || len(f.Number) > 10 {
		fail("number", "invalid check number", f.Number)
	}
	if !f.Amount.IsPositive() {
		fail("amount", "amount must be positive", f.Amount)
	}
	var err error
	if f.issued, err = time.Parse(time.DateOnly, f.IssueDate); err != nil {
		fail("issueDate", "invalid date", f.IssueDate)
	}
	f.goodFor = f.issued
	if f.GoodFor != "" {
		if f.goodFor, err = time.Parse(time.DateOnly, f.GoodFor); err != nil {
			fail("goodFor", "invalid date", f.GoodFor)
		} else if f.goodFor.Before(f.issued) {
			fail("goodFor", "\"good for\" date cannot be before the issue date", f.GoodFor)
		}
	}
	if d := f.IssuerDocument; d != nil {
		n := document.Normalize(*d)
		if n == "" {
			f.IssuerDocument = nil
		} else if !document.IsValid(n) {
			fail("issuerDocument", "invalid CPF or CNPJ", n)
		} else {
			f.IssuerDocument = &n
		}
	}
	if f.Notes != nil {
		if n := strings.TrimSpace(*f.Notes); n == "" {
			f.Notes = nil
		} else {
			f.Notes = &n
		}
	}
	return errs
}

type createInput struct {
	Body struct {
		Direction string `json:"direction" enum:"received,issued"`
		CheckFields
	}
}

type updateInput struct {
	ID   int64 `path:"id"`
	Body struct {
		CheckFields
		Version int32 `json:"version" minimum:"1"`
	}
}

type idInput struct {
	ID int64 `path:"id"`
}

type movementInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Kind             string  `json:"kind" enum:"deposit,clear,return,pass_on,redeem,cancel"`
		OccurredOn       string  `json:"occurredOn" format:"date"`
		CompanyAccountID *int64  `json:"companyAccountId,omitempty" minimum:"1" doc:"Deposit: where"`
		PartyID          *int64  `json:"partyId,omitempty" minimum:"1" doc:"Pass on: which supplier"`
		ReturnReason     *string `json:"returnReason,omitempty" enum:"11,12,13,14,20,21,22,25,28,31,35,44,48,49,other"`
		Notes            *string `json:"notes,omitempty" maxLength:"500"`
		Version          int32   `json:"version" minimum:"1"`
	}
}

type listInput struct {
	Direction   string `query:"direction" enum:"received,issued" default:"received"`
	Status      string `query:"status" enum:"in_hand,deposited,cleared,returned,passed_on,redeemed,cancelled,issued"`
	GoodForFrom string `query:"goodForFrom" format:"date"`
	GoodForTo   string `query:"goodForTo" format:"date"`
	Search      string `query:"search" maxLength:"60" doc:"Check number, issuer or customer/supplier"`
	Page        int32  `query:"page" minimum:"1" default:"1"`
	PageSize    int32  `query:"pageSize" minimum:"1" maximum:"100" default:"50"`
}

type listOutput struct {
	Body struct {
		Items  []Check       `json:"items"`
		Total  int64         `json:"total"`
		Totals []StatusTotal `json:"totals" doc:"Count and amount per status (whole direction, ignoring filters)"`
	}
}

type detailOutput struct{ Body CheckDetail }

type accountsOutput struct {
	Body struct {
		Items []CompanyAccountOption `json:"items"`
	}
}

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

type handler struct{ db postgres.DB }

// Register adiciona as rotas: ver exige checks.view; cadastrar e movimentar, checks.edit.
func Register(api huma.API, database postgres.DB) {
	h := &handler{db: database}
	tags := []string{"Checks"}

	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-checks", Method: http.MethodGet, Path: "/checks",
		Summary: "Checks received (wallet) or issued, with totals per status", Tags: tags,
	}, auth.ChecksView), h.list)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "check-company-accounts", Method: http.MethodGet, Path: "/checks/company-accounts",
		Summary: "Company accounts to deposit into or issue from", Tags: tags,
	}, auth.ChecksView), h.companyAccounts)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-check", Method: http.MethodGet, Path: "/checks/{id}",
		Summary: "A check with its movements", Tags: tags,
	}, auth.ChecksView), h.get)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "create-check", Method: http.MethodPost, Path: "/checks",
		Summary: "Register a check (received or issued)", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.ChecksEdit), h.create)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-check", Method: http.MethodPut, Path: "/checks/{id}",
		Summary:     "Fix the data of a check",
		Description: "Only before any movement (deposit, pass on...): after that, the history must stay as it was.",
		Tags:        tags,
	}, auth.ChecksEdit), h.update)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "move-check", Method: http.MethodPost, Path: "/checks/{id}/movements",
		Summary:     "Deposit, clear, return, pass on, redeem or cancel a check",
		Description: "Only the movements in `actions` are accepted. A return needs the reason (alínea).",
		Tags:        tags,
	}, auth.ChecksEdit), h.move)
}

func (h *handler) list(ctx context.Context, in *listInput) (*listOutput, error) {
	var from, to *time.Time
	for _, p := range []struct {
		s   string
		dst **time.Time
		loc string
	}{{in.GoodForFrom, &from, "query.goodForFrom"}, {in.GoodForTo, &to, "query.goodForTo"}} {
		if p.s == "" {
			continue
		}
		d, err := time.Parse(time.DateOnly, p.s)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: p.loc, Message: "invalid date", Value: p.s})
		}
		*p.dst = &d
	}
	var status, search *string
	if in.Status != "" {
		status = &in.Status
	}
	if s := strings.TrimSpace(in.Search); s != "" {
		search = &s
	}
	out := &listOutput{}
	out.Body.Items = []Check{}
	out.Body.Totals = []StatusTotal{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListChecks(ctx, db.ListChecksParams{
			Direction: in.Direction, Status: status, GoodForFrom: from, GoodForTo: to, Search: search,
			MaxRows: in.PageSize, Skip: (in.Page - 1) * in.PageSize,
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, fromList(r))
		}
		if out.Body.Total, err = tx.CountChecks(ctx, db.CountChecksParams{
			Direction: in.Direction, Status: status, GoodForFrom: from, GoodForTo: to, Search: search,
		}); err != nil {
			return err
		}
		totals, err := tx.CheckTotals(ctx, in.Direction)
		for _, t := range totals {
			out.Body.Totals = append(out.Body.Totals, StatusTotal{Status: t.Status, Quantity: t.Quantity, Total: t.Total})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) companyAccounts(ctx context.Context, _ *struct{}) (*accountsOutput, error) {
	out := &accountsOutput{}
	out.Body.Items = []CompanyAccountOption{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListCompanyAccountOptions(ctx)
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, CompanyAccountOption{
				ID: r.ID, IsDefault: r.IsDefault,
				Label: accountLabel(r.BankCode, deref(r.Branch), r.Number, r.NumberDigit, r.Label),
			})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) get(ctx context.Context, in *idInput) (*detailOutput, error) {
	var out CheckDetail
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &detailOutput{Body: out}, nil
}

func (h *handler) create(ctx context.Context, in *createInput) (*detailOutput, error) {
	b := in.Body
	f := b.CheckFields
	var out CheckDetail
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := h.checkRefs(ctx, tx, b.Direction, &f); err != nil {
			return err
		}
		status := StatusInHand
		if b.Direction == "issued" {
			status = StatusIssued
		}
		id, err := tx.CreateCheck(ctx, db.CreateCheckParams{
			Direction: b.Direction, Ispb: f.ISPB, Branch: f.Branch, Account: f.Account, Number: f.Number,
			Amount: f.Amount, IssueDate: f.issued, GoodFor: f.goodFor, IssuerName: f.IssuerName,
			IssuerDocument: f.IssuerDocument, PartyID: f.PartyID, CompanyAccountID: f.CompanyAccountID,
			Status: status, Notes: f.Notes,
		})
		if err != nil {
			return err
		}
		if err := tx.CreateCheckMovement(ctx, db.CreateCheckMovementParams{
			CheckID: id, Kind: KindRegister, OccurredOn: f.issued, CreatedBy: actor(ctx),
		}); err != nil {
			return err
		}
		out, err = load(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &detailOutput{Body: out}, nil
}

func (h *handler) update(ctx context.Context, in *updateInput) (*detailOutput, error) {
	f := in.Body.CheckFields
	var out CheckDetail
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		cur, err := tx.GetCheck(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.Version != in.Body.Version {
			return postgres.StaleError()
		}
		// Depois de depositado, repassado etc., os dados do cheque ficam como
		// estavam: o caminho dele tem que continuar fazendo sentido.
		n, err := tx.CountCheckMovements(ctx, in.ID)
		if err != nil {
			return err
		}
		if n > 0 {
			return huma.Error409Conflict("the check already has movements; its data can no longer be changed")
		}
		if err := h.checkRefs(ctx, tx, cur.Direction, &f); err != nil {
			return err
		}
		rows, err := tx.UpdateCheckData(ctx, db.UpdateCheckDataParams{
			ID: in.ID, Version: in.Body.Version, Ispb: f.ISPB, Branch: f.Branch, Account: f.Account,
			Number: f.Number, Amount: f.Amount, IssueDate: f.issued, GoodFor: f.goodFor,
			IssuerName: f.IssuerName, IssuerDocument: f.IssuerDocument, PartyID: f.PartyID,
			CompanyAccountID: f.CompanyAccountID, Notes: f.Notes,
		})
		if err != nil {
			return err
		}
		if rows == 0 {
			return postgres.StaleError()
		}
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &detailOutput{Body: out}, nil
}

func (h *handler) move(ctx context.Context, in *movementInput) (*detailOutput, error) {
	b := in.Body
	on, err := time.Parse(time.DateOnly, b.OccurredOn)
	if err != nil {
		return nil, fieldError("body.occurredOn", "invalid date", b.OccurredOn)
	}
	if on.After(today()) {
		return nil, fieldError("body.occurredOn", "date cannot be in the future", b.OccurredOn)
	}
	var out CheckDetail
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		cur, err := tx.GetCheck(ctx, in.ID)
		if err != nil {
			return err
		}
		if cur.Version != b.Version {
			return postgres.StaleError()
		}
		next, ok := Next(cur.Direction, cur.Status, b.Kind)
		if !ok {
			return huma.Error409Conflict("this movement is not possible in the check's current status")
		}
		if on.Before(cur.IssueDate) {
			return fieldError("body.occurredOn", "date cannot be before the issue date", b.OccurredOn)
		}
		var account, party *int64
		var reason *string
		addReturns := int16(0)
		switch b.Kind {
		case KindDeposit:
			if b.CompanyAccountID == nil {
				return fieldError("body.companyAccountId", "choose the account to deposit into", nil)
			}
			if ok, err := tx.IsCompanyBankAccount(ctx, *b.CompanyAccountID); err != nil {
				return err
			} else if !ok {
				return fieldError("body.companyAccountId", "company bank account not found", *b.CompanyAccountID)
			}
			account = b.CompanyAccountID
		case KindPassOn:
			if b.PartyID == nil {
				return fieldError("body.partyId", "choose the supplier", nil)
			}
			if ok, err := tx.IsSupplierParty(ctx, *b.PartyID); err != nil {
				return err
			} else if !ok {
				return fieldError("body.partyId", "supplier not found", *b.PartyID)
			}
			party = b.PartyID
		case KindReturn:
			if b.ReturnReason == nil {
				return fieldError("body.returnReason", "choose the return reason (alínea)", nil)
			}
			if !slices.Contains(ReturnReasons, *b.ReturnReason) {
				return fieldError("body.returnReason", "unknown return reason", *b.ReturnReason)
			}
			reason = b.ReturnReason
			addReturns = 1
		}
		notes := b.Notes
		if notes != nil {
			if n := strings.TrimSpace(*notes); n == "" {
				notes = nil
			} else {
				notes = &n
			}
		}
		if b.Kind == KindReturn && *b.ReturnReason == "other" && notes == nil {
			return fieldError("body.notes", "describe the return reason", nil)
		}
		if err := settleReceipts(ctx, tx, in.ID, b.Kind, reason); err != nil {
			return err
		}
		if err := tx.CreateCheckMovement(ctx, db.CreateCheckMovementParams{
			CheckID: in.ID, Kind: b.Kind, OccurredOn: on, CompanyAccountID: account, PartyID: party,
			ReturnReason: reason, Notes: notes, CreatedBy: actor(ctx),
		}); err != nil {
			return err
		}
		rows, err := tx.SetCheckStatus(ctx, db.SetCheckStatusParams{
			ID: in.ID, Version: b.Version, Status: next, AddReturns: addReturns, CompanyAccountID: account,
		})
		if err != nil {
			return err
		}
		if rows == 0 {
			return postgres.StaleError()
		}
		out, err = load(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &detailOutput{Body: out}, nil
}

// settleReceipts acerta as parcelas pagas com o cheque: devolvido ou
// resgatado pelo cliente, os recebimentos são estornados e as parcelas
// reabrem; cancelar um cheque usado num recebimento não pode (estorne antes).
func settleReceipts(ctx context.Context, tx postgres.Tx, checkID int64, kind string, returnReason *string) error {
	id := checkID
	switch kind {
	case KindCancel:
		used, err := tx.SumCheckActiveReceipts(ctx, &id)
		if err != nil {
			return err
		}
		if used.IsPositive() {
			return huma.Error409Conflict("this check paid installments of a sale; reverse those receipts first")
		}
	case KindReturn, KindRedeem:
		why := "Cheque resgatado pelo cliente"
		if kind == KindReturn {
			why = "Cheque devolvido"
			if returnReason != nil {
				why += " (alínea " + *returnReason + ")"
			}
		}
		rows, err := tx.ReverseCheckReceipts(ctx, db.ReverseCheckReceiptsParams{CheckID: &id, ReverseReason: &why, ReversedBy: actor(ctx)})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := tx.AddInstallmentPaid(ctx, db.AddInstallmentPaidParams{ID: r.InstallmentID, Delta: r.Amount.Neg()}); err != nil {
				return err
			}
		}
	}
	return nil
}

// CreateReceived cadastra um cheque recebido dentro de uma transação já
// aberta: o recebimento de uma parcela com cheque usa isto, e o cheque e o
// recebimento gravam juntos ou nenhum dos dois. loc é onde estão os campos
// na entrada ("body.check").
func CreateReceived(ctx context.Context, tx postgres.Tx, f CheckFields, partyID *int64, loc string) (int64, error) {
	if errs := f.Resolve(nil, huma.NewPathBuffer([]byte(loc), len(loc))); len(errs) > 0 {
		return 0, huma.Error422UnprocessableEntity("validation failed", errs...)
	}
	if f.PartyID == nil {
		f.PartyID = partyID
	}
	h := &handler{}
	if err := h.checkRefs(ctx, tx, "received", &f); err != nil {
		return 0, err
	}
	id, err := tx.CreateCheck(ctx, db.CreateCheckParams{
		Direction: "received", Ispb: f.ISPB, Branch: f.Branch, Account: f.Account, Number: f.Number,
		Amount: f.Amount, IssueDate: f.issued, GoodFor: f.goodFor, IssuerName: f.IssuerName,
		IssuerDocument: f.IssuerDocument, PartyID: f.PartyID, Status: StatusInHand, Notes: f.Notes,
	})
	if err != nil {
		return 0, mapError(err)
	}
	if err := tx.CreateCheckMovement(ctx, db.CreateCheckMovementParams{
		CheckID: id, Kind: KindRegister, OccurredOn: f.issued, CreatedBy: actor(ctx),
	}); err != nil {
		return 0, err
	}
	return id, nil
}

// checkRefs confere banco, pessoa e conta da empresa; o emitido sem
// emitente leva o nome da empresa.
func (h *handler) checkRefs(ctx context.Context, tx postgres.Tx, direction string, f *CheckFields) error {
	banks, err := tx.ListFinancialInstitutionsByISPB(ctx, []string{f.ISPB})
	if err != nil {
		return err
	}
	if len(banks) == 0 {
		return fieldError("body.ispb", "bank not found", f.ISPB)
	}
	if direction == "issued" {
		if f.CompanyAccountID == nil {
			return fieldError("body.companyAccountId", "choose the company account the check is from", nil)
		}
		if ok, err := tx.IsCompanyBankAccount(ctx, *f.CompanyAccountID); err != nil {
			return err
		} else if !ok {
			return fieldError("body.companyAccountId", "company bank account not found", *f.CompanyAccountID)
		}
		if f.IssuerName == "" {
			c, err := tx.GetCompany(ctx)
			if err != nil {
				return err
			}
			f.IssuerName = c.Name
			f.IssuerDocument = c.Document
		}
	} else {
		f.CompanyAccountID = nil
	}
	if len(f.IssuerName) < 2 {
		return fieldError("body.issuerName", "inform the account holder (issuer)", f.IssuerName)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Auxiliares
// ---------------------------------------------------------------------------

func load(ctx context.Context, tx postgres.Tx, id int64) (CheckDetail, error) {
	r, err := tx.GetCheck(ctx, id)
	if err != nil {
		return CheckDetail{}, err
	}
	c := Check{
		ID: r.ID, Direction: r.Direction, Branch: r.Branch, Account: r.Account, Number: r.Number,
		Amount: r.Amount, IssueDate: r.IssueDate.Format(time.DateOnly), GoodFor: r.GoodFor.Format(time.DateOnly),
		IssuerName: r.IssuerName, IssuerDocument: r.IssuerDocument, Party: partyRef(r.PartyID, r.PartyTradeName, r.PartyLegalName),
		CompanyAccountID: r.CompanyAccountID, Status: r.Status, ReturnsCount: int(r.ReturnsCount), Notes: r.Notes,
		Version: r.Version, UpdatedAt: r.UpdatedAt,
	}
	c.Bank = BankRef{ISPB: r.Ispb, Code: r.BankCode, ShortName: r.BankShortName}
	moves, err := tx.ListCheckMovements(ctx, id)
	if err != nil {
		return CheckDetail{}, err
	}
	out := CheckDetail{Check: c, Movements: []Movement{}, Actions: Allowed(r.Direction, r.Status)}
	for _, m := range moves {
		mv := Movement{
			ID: m.ID, Kind: m.Kind, OccurredOn: m.OccurredOn.Format(time.DateOnly), Party: partyRef(m.PartyID, m.PartyTradeName, m.PartyLegalName),
			ReturnReason: m.ReturnReason, Notes: m.Notes, CreatedBy: m.CreatedByName, CreatedAt: m.CreatedAt,
		}
		if m.AccountNumber != nil {
			l := accountLabel(m.BankCode, deref(m.AccountBranch), m.AccountNumber, nil, m.AccountLabel)
			mv.CompanyAccount = &l
		}
		out.Movements = append(out.Movements, mv)
	}
	out.Editable = len(out.Movements) <= 1 && (r.Status == StatusInHand || r.Status == StatusIssued)
	return out, nil
}

func fromList(r db.ListChecksRow) Check {
	return Check{
		ID: r.ID, Direction: r.Direction, Bank: BankRef{ISPB: r.Ispb, Code: r.BankCode, ShortName: r.BankShortName},
		Branch: r.Branch, Account: r.Account, Number: r.Number, Amount: r.Amount,
		IssueDate: r.IssueDate.Format(time.DateOnly), GoodFor: r.GoodFor.Format(time.DateOnly),
		IssuerName: r.IssuerName, IssuerDocument: r.IssuerDocument, Party: partyRef(r.PartyID, r.PartyTradeName, r.PartyLegalName),
		CompanyAccountID: r.CompanyAccountID, Status: r.Status, ReturnsCount: int(r.ReturnsCount), Notes: r.Notes,
		Version: r.Version, UpdatedAt: r.UpdatedAt,
	}
}

func partyRef(id *int64, trade, legal *string) *PartyRef {
	if id == nil {
		return nil
	}
	name := deref(legal)
	if trade != nil && *trade != "" {
		name = *trade
	}
	return &PartyRef{ID: *id, Name: name}
}

// accountLabel: "341 · ag. 0910 · cc 12345-1 (Cobrança)".
func accountLabel(code *string, branch string, number, digit, label *string) string {
	s := ""
	if code != nil {
		s = *code + " · "
	}
	s += "ag. " + branch + " · cc " + deref(number)
	if digit != nil {
		s += "-" + *digit
	}
	if label != nil && *label != "" {
		s += " (" + *label + ")"
	}
	return s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func actor(ctx context.Context) *int64 {
	if s, ok := auth.FromContext(ctx); ok {
		return &s.UserID
	}
	return nil
}

func fieldError(location, msg string, v any) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: msg, Value: v})
}

// today: o dia no Rio (às 22h de Brasília já é amanhã em UTC).
func today() time.Time {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*3600)
	}
	n := time.Now().In(loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func mapError(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return huma.Error404NotFound("check not found")
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "checks_unique_idx":
		return huma.Error409Conflict("this check is already registered (same bank, branch, account and number)")
	case errors.As(err, &pgErr) && pgErr.Code == "23503" && strings.Contains(pgErr.ConstraintName, "party"):
		return fieldError("body.partyId", "person not found", nil)
	}
	return err
}
