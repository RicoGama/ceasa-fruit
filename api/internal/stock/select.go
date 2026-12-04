package stock

// Faisão Select: classificar parte de um lote como Select (e desclassificar).
//
// Um lote convencional (ex.: 100 caixas) pode ter parte das caixas
// classificada como Select depois de conferir os critérios da ficha do
// produto. Essas caixas saem do lote de origem e vão para o lote Select dele
// (um por lote de origem, criado na primeira classificação, com a mesma
// entrada, fornecedor, local e validade). Desclassificar devolve ao lote de
// origem. Tudo fica registrado: a movimentação nos dois lotes (select_out /
// select_in) e a classificação com os critérios conferidos.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
)

const (
	LineConventional = "conventional"
	LineSelect       = "select"
)

// SelectLotRef: o lote Select de um lote convencional.
type SelectLotRef struct {
	ID      int64             `json:"id"`
	Code    string            `json:"code"`
	Balance quantity.Quantity `json:"balance"`
}

// SelectClassification: uma classificação (ou desclassificação) registrada.
type SelectClassification struct {
	ID         int64             `json:"id"`
	Direction  string            `json:"direction" enum:"classify,declassify"`
	Quantity   quantity.Quantity `json:"quantity"`
	LotCode    string            `json:"lotCode" doc:"Lot it came from (conventional)"`
	SelectCode string            `json:"selectCode" doc:"Select lot"`
	Criteria   []string          `json:"criteria" doc:"Criteria checked"`
	Notes      *string           `json:"notes"`
	CreatedBy  *string           `json:"createdBy"`
	CreatedAt  time.Time         `json:"createdAt"`
}

type classifyInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Quantity quantity.Quantity `json:"quantity" doc:"Stock units (boxes...) that passed the Select criteria"`
		Criteria []string          `json:"criteria" maxItems:"12" doc:"The checklist items confirmed: all of the product's criteria"`
		Notes    *string           `json:"notes,omitempty" maxLength:"300"`
	}
}

type declassifyInput struct {
	ID   int64 `path:"id" doc:"The Select lot"`
	Body struct {
		Quantity quantity.Quantity `json:"quantity" doc:"Stock units going back to the conventional lot"`
		Notes    *string           `json:"notes,omitempty" maxLength:"300" doc:"Why (e.g. lost the standard)"`
	}
}

type classifyOutput struct {
	Body struct {
		Lot       LotDetail `json:"lot" doc:"The conventional lot, as it is now"`
		SelectLot LotDetail `json:"selectLot" doc:"Its Select lot, as it is now (to print the labels)"`
	}
}

func registerSelect(api huma.API, h *handler, tags []string) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "classify-select", Method: http.MethodPost, Path: "/stock/lots/{id}/select",
		Summary:     "Classify part of a lot as Faisão Select",
		Description: "The units leave the lot and go to its Select lot (created on the first time). All the product's criteria must be checked.",
		Tags:        tags,
	}, auth.SelectClassify), h.classify)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "declassify-select", Method: http.MethodPost, Path: "/stock/lots/{id}/unselect",
		Summary: "Return units of a Select lot to the conventional lot it came from", Tags: tags,
	}, auth.SelectClassify), h.declassify)
}

func (h *handler) classify(ctx context.Context, in *classifyInput) (*classifyOutput, error) {
	b := in.Body
	if !b.Quantity.IsPositive() {
		return nil, fieldError("body.quantity", "quantity must be positive", b.Quantity)
	}
	out := &classifyOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		lot, err := tx.LockLot(ctx, in.ID)
		if err != nil {
			return err
		}
		if lot.Line != LineConventional {
			return huma.Error422UnprocessableEntity("this lot is already Faisão Select")
		}
		prod, err := tx.GetProductSelect(ctx, lot.ProductID)
		if err != nil {
			return err
		}
		if !prod.SelectEligible {
			return huma.Error422UnprocessableEntity("this product is not eligible for Faisão Select")
		}
		if missing := missingCriteria(prod.SelectCriteria, b.Criteria); len(missing) > 0 {
			return fieldError("body.criteria", "check all the Select criteria: "+strings.Join(missing, "; "), b.Criteria)
		}
		if b.Quantity > lot.Balance {
			return fieldError("body.quantity", fmt.Sprintf("the lot has only %s left", lot.Balance.Format()), b.Quantity)
		}
		// O lote Select dele: soma no que já existe ou cria.
		var selectID int64
		existing, err := tx.GetSelectLotOf(ctx, &lot.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if selectID, err = tx.CreateSelectLot(ctx, db.CreateSelectLotParams{Quantity: b.Quantity, ParentLotID: lot.ID}); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			selectID = existing.ID
			if err := tx.AddSelectLotQuantity(ctx, db.AddSelectLotQuantityParams{Quantity: b.Quantity, SelectLotID: selectID}); err != nil {
				return err
			}
		}
		notes, by := trim(b.Notes), actor(ctx)
		if err := tx.AddLotBalance(ctx, db.AddLotBalanceParams{ID: lot.ID, Delta: b.Quantity.Neg()}); err != nil {
			return err
		}
		if err := moves(ctx, tx, lot.ID, selectID, b.Quantity, notes, by); err != nil {
			return err
		}
		if err := tx.CreateSelectClassification(ctx, db.CreateSelectClassificationParams{
			LotID: lot.ID, SelectLotID: selectID, Direction: "classify", Quantity: b.Quantity,
			Criteria: prod.SelectCriteria, Notes: notes, CreatedBy: by,
		}); err != nil {
			return err
		}
		return h.loadPair(ctx, tx, lot.ID, selectID, out)
	})
	if err != nil {
		return nil, mapError(err)
	}
	return out, nil
}

func (h *handler) declassify(ctx context.Context, in *declassifyInput) (*classifyOutput, error) {
	b := in.Body
	if !b.Quantity.IsPositive() {
		return nil, fieldError("body.quantity", "quantity must be positive", b.Quantity)
	}
	out := &classifyOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		// Trava na mesma ordem da classificação (origem, depois Select): as
		// duas ao mesmo tempo não se travam uma à outra.
		info, err := tx.GetLot(ctx, in.ID)
		if err != nil {
			return err
		}
		if info.Line != LineSelect || info.ParentLotID == nil {
			return huma.Error422UnprocessableEntity("this lot is not Faisão Select")
		}
		parent := *info.ParentLotID
		if _, err := tx.LockLot(ctx, parent); err != nil {
			return err
		}
		sel, err := tx.LockLot(ctx, in.ID)
		if err != nil {
			return err
		}
		if b.Quantity > sel.Balance {
			return fieldError("body.quantity", fmt.Sprintf("the lot has only %s left", sel.Balance.Format()), b.Quantity)
		}
		notes, by := trim(b.Notes), actor(ctx)
		if err := tx.AddLotBalance(ctx, db.AddLotBalanceParams{ID: sel.ID, Delta: b.Quantity.Neg()}); err != nil {
			return err
		}
		if err := tx.AddLotBalance(ctx, db.AddLotBalanceParams{ID: parent, Delta: b.Quantity}); err != nil {
			return err
		}
		if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
			LotID: sel.ID, Kind: "select_out", Quantity: b.Quantity.Neg(), Notes: notes, CreatedBy: by, RelatedLotID: &parent,
		}); err != nil {
			return err
		}
		if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
			LotID: parent, Kind: "select_in", Quantity: b.Quantity, Notes: notes, CreatedBy: by, RelatedLotID: &sel.ID,
		}); err != nil {
			return err
		}
		if err := tx.CreateSelectClassification(ctx, db.CreateSelectClassificationParams{
			LotID: parent, SelectLotID: sel.ID, Direction: "declassify", Quantity: b.Quantity, Criteria: []string{}, Notes: notes, CreatedBy: by,
		}); err != nil {
			return err
		}
		return h.loadPair(ctx, tx, parent, sel.ID, out)
	})
	if err != nil {
		return nil, mapError(err)
	}
	return out, nil
}

// moves: as duas movimentações da classificação (sai do de origem, entra no Select).
func moves(ctx context.Context, tx postgres.Tx, from, to int64, qty quantity.Quantity, notes *string, by *int64) error {
	if err := tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
		LotID: from, Kind: "select_out", Quantity: qty.Neg(), Notes: notes, CreatedBy: by, RelatedLotID: &to,
	}); err != nil {
		return err
	}
	return tx.CreateStockMovement(ctx, db.CreateStockMovementParams{
		LotID: to, Kind: "select_in", Quantity: qty, Notes: notes, CreatedBy: by, RelatedLotID: &from,
	})
}

func (h *handler) loadPair(ctx context.Context, tx postgres.Tx, lotID, selectID int64, out *classifyOutput) error {
	var err error
	if out.Body.Lot, err = loadLot(ctx, tx, lotID); err != nil {
		return err
	}
	out.Body.SelectLot, err = loadLot(ctx, tx, selectID)
	return err
}

// missingCriteria: os critérios da ficha que não vieram marcados (sem
// diferenciar maiúsculas e espaços).
func missingCriteria(required, checked []string) []string {
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	got := make([]string, 0, len(checked))
	for _, c := range checked {
		got = append(got, norm(c))
	}
	var missing []string
	for _, r := range required {
		if !slices.Contains(got, norm(r)) {
			missing = append(missing, r)
		}
	}
	return missing
}

// loadSelect completa o detalhe do lote com o que é da Select: a ficha do
// produto, o lote Select (se for convencional) e as classificações.
func loadSelect(ctx context.Context, tx postgres.Tx, out *LotDetail) error {
	prod, err := tx.GetProductSelect(ctx, out.Product.ID)
	if err != nil {
		return err
	}
	out.SelectEligible, out.SelectCriteria = prod.SelectEligible, prod.SelectCriteria
	if out.SelectCriteria == nil {
		out.SelectCriteria = []string{}
	}
	if out.Line == LineConventional {
		sel, err := tx.GetSelectLotOfRead(ctx, &out.ID)
		switch {
		case err == nil:
			out.SelectLot = &SelectLotRef{ID: sel.ID, Code: Code(sel.ID), Balance: sel.Balance}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
	}
	rows, err := tx.ListLotClassifications(ctx, out.ID)
	if err != nil {
		return err
	}
	out.Classifications = make([]SelectClassification, 0, len(rows))
	for _, r := range rows {
		crit := r.Criteria
		if crit == nil {
			crit = []string{}
		}
		out.Classifications = append(out.Classifications, SelectClassification{
			ID: r.ID, Direction: r.Direction, Quantity: r.Quantity, LotCode: Code(r.LotID), SelectCode: Code(r.SelectLotID),
			Criteria: crit, Notes: r.Notes, CreatedBy: r.CreatedByName, CreatedAt: r.CreatedAt,
		})
	}
	return nil
}

func setLine(l *Lot, line string, parent *int64) {
	l.Line = line
	if l.Line == "" {
		l.Line = LineConventional
	}
	if parent != nil {
		l.ParentLotID = parent
		c := Code(*parent)
		l.ParentCode = &c
	}
}

func codePtr(id *int64) *string {
	if id == nil {
		return nil
	}
	c := Code(*id)
	return &c
}

func optLine(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
