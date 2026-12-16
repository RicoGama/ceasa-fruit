package stock

// Qualidade do lote: avaliação (lote fora da venda até liberar), prioridade de
// saída, fotos e a fila de pedidos com falta.

import (
	"context"
	"fmt"
	"io"
	"net/http"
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
	maxPhotoBytes = 10 << 20 // a tela reduz a foto antes de enviar; isto é o teto
	maxLotPhotos  = 20
)

// LotEvent: algo que aconteceu com o lote além do saldo.
type LotEvent struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind" enum:"hold,release,priority_on,priority_off,photo_added,photo_removed"`
	Notes     *string   `json:"notes"`
	CreatedBy *string   `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

// LotPhoto: uma foto do lote (a imagem vem em /stock/lots/{id}/photos/{photoId}).
type LotPhoto struct {
	ID          int64     `json:"id"`
	ContentType string    `json:"contentType"`
	Size        int32     `json:"size"`
	Caption     *string   `json:"caption"`
	CreatedBy   *string   `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

// HeldLot: um lote na fila de avaliação.
type HeldLot struct {
	ID         int64             `json:"id"`
	Code       string            `json:"code"`
	Product    StockRef          `json:"product"`
	StockUnit  string            `json:"stockUnit"`
	Balance    quantity.Quantity `json:"balance"`
	HoldReason string            `json:"holdReason"`
	HeldAt     time.Time         `json:"heldAt"`
	HeldBy     *string           `json:"heldBy"`
	ReceivedOn string            `json:"receivedOn" format:"date"`
	Weekday    string            `json:"weekday"`
	Unit       StockRef          `json:"unit"`
	Location   string            `json:"location"`
	Photos     int32             `json:"photos"`
}

// ShortageItem: um produto do pedido que o estoque livre não cobre.
type ShortageItem struct {
	Product   StockRef          `json:"product"`
	Line      string            `json:"line" enum:"conventional,select"`
	StockUnit string            `json:"stockUnit"`
	Ordered   quantity.Quantity `json:"ordered" doc:"In this order, in stock units"`
	Short     quantity.Quantity `json:"short" doc:"What is missing for this order (earlier deliveries come first)"`
	Free      quantity.Quantity `json:"free" doc:"Free balance of the product in the box now (without lots on hold)"`
}

// Shortage: um pedido confirmado com falta de estoque.
type Shortage struct {
	SaleID       int64          `json:"saleId"`
	SaleNumber   int64          `json:"saleNumber"`
	Customer     *StockRef      `json:"customer"`
	DeliveryDate *string        `json:"deliveryDate" format:"date"`
	SoldAt       time.Time      `json:"soldAt"`
	Unit         StockRef       `json:"unit"`
	Waiting      bool           `json:"waiting" doc:"Someone decided to wait for restock"`
	WaitingNote  *string        `json:"waitingNote"`
	WaitingBy    *string        `json:"waitingBy"`
	WaitingSince *time.Time     `json:"waitingSince"`
	Items        []ShortageItem `json:"items"`
}

type holdInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason string `json:"reason" minLength:"1" maxLength:"300" doc:"Why it is under evaluation"`
	}
}

type releaseInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Notes *string `json:"notes,omitempty" maxLength:"300" doc:"What the evaluation found"`
	}
}

type priorityInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Reason *string `json:"reason" maxLength:"300" doc:"Why it must leave first; null = back to the normal order"`
	}
}

type photoUploadInput struct {
	ID      int64 `path:"id"`
	RawBody huma.MultipartFormFiles[struct {
		File    huma.FormFile `form:"file" required:"true" doc:"The photo (JPEG, PNG or WebP; the type is read from the content)"`
		Caption string        `form:"caption" required:"false" doc:"What it shows"`
	}]
}

type photoInput struct {
	ID      int64 `path:"id"`
	PhotoID int64 `path:"photoId"`
}

type photoFileOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

type heldInput struct {
	UnitID int64 `query:"unitId" minimum:"0" doc:"Only this box (empty = all)"`
}

type heldOutput struct {
	Body struct {
		Items []HeldLot `json:"items"`
	}
}

type shortagesInput struct {
	UnitID int64 `query:"unitId" minimum:"0" doc:"Only this box (empty = all)"`
	SaleID int64 `query:"saleId" minimum:"0" doc:"Only this sale"`
}

type shortagesOutput struct {
	Body struct {
		Items   []Shortage `json:"items"`
		Pending int        `json:"pending" doc:"Orders with shortage nobody decided on yet (the menu badge)"`
	}
}

type ackInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Note *string `json:"note,omitempty" maxLength:"300" doc:"E.g. the supplier delivers tomorrow"`
	}
}

type saleIDInput struct {
	ID int64 `path:"id"`
}

type emptyOutput struct{}

func registerQuality(api huma.API, h *handler, tags []string) {
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "hold-lot", Method: http.MethodPost, Path: "/stock/lots/{id}/hold",
		Summary: "Put a lot on hold (under evaluation): out of sales and transfers until released", Tags: tags,
	}, auth.StockEdit), h.hold)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "release-lot", Method: http.MethodPost, Path: "/stock/lots/{id}/release",
		Summary: "Release a lot on hold: it can be sold again", Tags: tags,
	}, auth.StockEdit), h.release)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "set-lot-priority", Method: http.MethodPut, Path: "/stock/lots/{id}/priority",
		Summary: "Mark a lot to leave first (or back to the normal order)", Tags: tags,
	}, auth.StockEdit), h.priority)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "add-lot-photo", Method: http.MethodPost, Path: "/stock/lots/{id}/photos",
		Summary: "Add a photo to a lot (receiving, evaluation)", Tags: tags, DefaultStatus: http.StatusCreated,
	}, auth.StockEdit), h.addPhoto)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-lot-photo", Method: http.MethodGet, Path: "/stock/lots/{id}/photos/{photoId}",
		Summary: "A photo of a lot", Tags: tags,
	}, auth.StockView), h.photo)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "delete-lot-photo", Method: http.MethodDelete, Path: "/stock/lots/{id}/photos/{photoId}",
		Summary: "Remove a photo of a lot", Tags: tags,
	}, auth.StockEdit), h.deletePhoto)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-held-lots", Method: http.MethodGet, Path: "/stock/held",
		Summary: "Lots on hold with balance (the evaluation queue), oldest first", Tags: tags,
	}, auth.StockView), h.held)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-shortages", Method: http.MethodGet, Path: "/stock/shortages",
		Summary:     "Confirmed orders the free stock does not cover",
		Description: "The free balance (without lots on hold) goes to the orders in delivery order; what is beyond it is each order's shortage. Computed on the fly: goods arriving take orders out of the list.",
		Tags:        tags,
	}, auth.StockView, auth.SalesView), h.shortages)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "ack-shortage", Method: http.MethodPost, Path: "/stock/shortages/{id}/wait",
		Summary: "Decide to wait for restock (the order leaves the pending list)", Tags: tags,
	}, auth.SalesEdit), h.ackShortage)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "clear-shortage-ack", Method: http.MethodDelete, Path: "/stock/shortages/{id}/wait",
		Summary: "Undo \"wait for restock\"", Tags: tags,
	}, auth.SalesEdit), h.clearAck)
}

// holdLot põe o lote em avaliação e registra no histórico (também usado na entrada).
func holdLot(ctx context.Context, tx postgres.Tx, id int64, reason string) error {
	n, err := tx.HoldLot(ctx, db.HoldLotParams{ID: id, Reason: &reason, By: actor(ctx)})
	if err != nil {
		return err
	}
	if n == 0 {
		return huma.Error409Conflict("the lot is already on hold")
	}
	return tx.CreateLotEvent(ctx, db.CreateLotEventParams{LotID: id, Kind: "hold", Notes: &reason, CreatedBy: actor(ctx)})
}

func (h *handler) hold(ctx context.Context, in *holdInput) (*lotOutput, error) {
	reason := strings.TrimSpace(in.Body.Reason)
	if reason == "" {
		return nil, fieldError("body.reason", "inform why the lot is under evaluation", in.Body.Reason)
	}
	return h.change(ctx, in.ID, func(tx postgres.Tx, balance quantity.Quantity) error {
		if !balance.IsPositive() {
			return huma.Error409Conflict("the lot has no balance")
		}
		return holdLot(ctx, tx, in.ID, reason)
	})
}

func (h *handler) release(ctx context.Context, in *releaseInput) (*lotOutput, error) {
	return h.change(ctx, in.ID, func(tx postgres.Tx, _ quantity.Quantity) error {
		n, err := tx.ReleaseLot(ctx, in.ID)
		if err != nil {
			return err
		}
		if n == 0 {
			return huma.Error409Conflict("the lot is not on hold")
		}
		return tx.CreateLotEvent(ctx, db.CreateLotEventParams{LotID: in.ID, Kind: "release", Notes: trim(in.Body.Notes), CreatedBy: actor(ctx)})
	})
}

func (h *handler) priority(ctx context.Context, in *priorityInput) (*lotOutput, error) {
	reason := trim(in.Body.Reason)
	return h.change(ctx, in.ID, func(tx postgres.Tx, balance quantity.Quantity) error {
		if reason != nil && !balance.IsPositive() {
			return huma.Error409Conflict("the lot has no balance")
		}
		n, err := tx.SetLotPriority(ctx, db.SetLotPriorityParams{ID: in.ID, Reason: reason})
		if err != nil || n == 0 {
			return err // já estava assim: nada a registrar
		}
		kind := "priority_on"
		if reason == nil {
			kind = "priority_off"
		}
		return tx.CreateLotEvent(ctx, db.CreateLotEventParams{LotID: in.ID, Kind: kind, Notes: reason, CreatedBy: actor(ctx)})
	})
}

func (h *handler) addPhoto(ctx context.Context, in *photoUploadInput) (*lotOutput, error) {
	form := in.RawBody.Data()
	caption := form.Caption
	if f := in.RawBody.Form; f != nil && caption == "" && len(f.Value["caption"]) > 0 {
		caption = f.Value["caption"][0] // o Huma não preenche o campo opcional
	}
	data, err := io.ReadAll(io.LimitReader(form.File, maxPhotoBytes+1))
	if err != nil {
		return nil, huma.Error400BadRequest("could not read the photo")
	}
	if len(data) == 0 {
		return nil, fieldError("body.file", "empty photo", nil)
	}
	if len(data) > maxPhotoBytes {
		return nil, fieldError("body.file", "photo too large (up to 10 MB)", len(data))
	}
	// O tipo vem do conteúdo, não do nome: só imagem entra.
	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, fieldError("body.file", "send a JPEG, PNG or WebP photo", ct)
	}
	if len([]rune(caption)) > 200 {
		return nil, fieldError("body.caption", "caption too long (up to 200)", len(caption))
	}
	captionText := trim(&caption)
	return h.change(ctx, in.ID, func(tx postgres.Tx, _ quantity.Quantity) error {
		photos, err := tx.ListLotPhotos(ctx, in.ID)
		if err != nil {
			return err
		}
		if len(photos) >= maxLotPhotos {
			return huma.Error409Conflict(fmt.Sprintf("the lot already has %d photos", maxLotPhotos))
		}
		if _, err := tx.CreateLotPhoto(ctx, db.CreateLotPhotoParams{
			LotID: in.ID, ContentType: ct, SizeBytes: int32(len(data)), Data: data, Caption: captionText, CreatedBy: actor(ctx),
		}); err != nil {
			return err
		}
		return tx.CreateLotEvent(ctx, db.CreateLotEventParams{LotID: in.ID, Kind: "photo_added", Notes: captionText, CreatedBy: actor(ctx)})
	})
}

func (h *handler) photo(ctx context.Context, in *photoInput) (*photoFileOutput, error) {
	var p db.GetLotPhotoRow
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) (err error) {
		p, err = tx.GetLotPhoto(ctx, db.GetLotPhotoParams{ID: in.PhotoID, LotID: in.ID})
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	// A foto não muda (apagar e enviar outra gera outro id): pode guardar.
	return &photoFileOutput{ContentType: p.ContentType, CacheControl: "private, max-age=86400, immutable", Body: p.Data}, nil
}

func (h *handler) deletePhoto(ctx context.Context, in *photoInput) (*lotOutput, error) {
	return h.change(ctx, in.ID, func(tx postgres.Tx, _ quantity.Quantity) error {
		n, err := tx.DeleteLotPhoto(ctx, db.DeleteLotPhotoParams{ID: in.PhotoID, LotID: in.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return pgx.ErrNoRows
		}
		return tx.CreateLotEvent(ctx, db.CreateLotEventParams{LotID: in.ID, Kind: "photo_removed", CreatedBy: actor(ctx)})
	})
}

func (h *handler) held(ctx context.Context, in *heldInput) (*heldOutput, error) {
	out := &heldOutput{}
	out.Body.Items = []HeldLot{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListHeldLots(ctx, optID(in.UnitID))
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, HeldLot{
				ID: r.ID, Code: Code(r.ID), Product: StockRef{ID: r.ProductID, Name: productName(r.ProductName, r.ProductVariety, r.ProductGrade)},
				StockUnit: r.StockUnit, Balance: r.Balance, HoldReason: deref(r.HoldReason), HeldAt: derefTime(r.HeldAt), HeldBy: r.HeldByName,
				ReceivedOn: r.ReceivedOn.Format(time.DateOnly), Weekday: Weekday(r.ReceivedOn),
				Unit: StockRef{ID: r.UnitID, Name: r.UnitName}, Location: r.LocationName, Photos: r.Photos,
			})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) shortages(ctx context.Context, in *shortagesInput) (*shortagesOutput, error) {
	out := &shortagesOutput{}
	out.Body.Items = []Shortage{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		rows, err := tx.ListShortages(ctx, db.ListShortagesParams{UnitID: optID(in.UnitID), SaleID: optID(in.SaleID)})
		if err != nil {
			return err
		}
		out.Body.Items = groupShortages(rows)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, s := range out.Body.Items {
		if !s.Waiting {
			out.Body.Pending++
		}
	}
	return out, nil
}

// groupShortages junta as linhas (uma por produto) em pedidos, na ordem da consulta.
func groupShortages(rows []db.ListShortagesRow) []Shortage {
	out := []Shortage{}
	idx := map[int64]int{}
	for _, r := range rows {
		i, ok := idx[r.SaleID]
		if !ok {
			s := Shortage{
				SaleID: r.SaleID, SaleNumber: r.SaleNumber, SoldAt: r.SoldAt, Unit: StockRef{ID: r.UnitID, Name: r.UnitName},
				Waiting: r.ShortageAckAt != nil, WaitingNote: r.ShortageAckNote, WaitingBy: r.ShortageAckByName, WaitingSince: r.ShortageAckAt,
				Items: []ShortageItem{},
			}
			if r.CustomerID != nil {
				s.Customer = &StockRef{ID: *r.CustomerID, Name: r.CustomerName}
			}
			if r.DeliveryDate != nil {
				d := r.DeliveryDate.Format(time.DateOnly)
				s.DeliveryDate = &d
			}
			out = append(out, s)
			i = len(out) - 1
			idx[r.SaleID] = i
		}
		out[i].Items = append(out[i].Items, ShortageItem{
			Product: StockRef{ID: r.ProductID, Name: productName(r.ProductName, r.ProductVariety, r.ProductGrade)}, Line: r.Line,
			StockUnit: r.StockUnit, Ordered: r.Ordered, Short: r.Short, Free: r.Free,
		})
	}
	return out
}

func (h *handler) ackShortage(ctx context.Context, in *ackInput) (*emptyOutput, error) {
	by := actor(ctx)
	if by == nil {
		return nil, huma.Error401Unauthorized("not signed in")
	}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.AckShortage(ctx, db.AckShortageParams{ID: in.ID, By: by, Note: trim(in.Body.Note)})
		if err != nil {
			return err
		}
		if n == 0 {
			return huma.Error409Conflict("only confirmed orders can wait for restock")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptyOutput{}, nil
}

func (h *handler) clearAck(ctx context.Context, in *saleIDInput) (*emptyOutput, error) {
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		_, err := tx.ClearShortageAck(ctx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &emptyOutput{}, nil
}

// loadQuality completa o detalhe do lote com o histórico de qualidade e as fotos.
func loadQuality(ctx context.Context, tx postgres.Tx, out *LotDetail) error {
	out.Events, out.PhotoList = []LotEvent{}, []LotPhoto{}
	events, err := tx.ListLotEvents(ctx, out.ID)
	if err != nil {
		return err
	}
	for _, e := range events {
		out.Events = append(out.Events, LotEvent{ID: e.ID, Kind: e.Kind, Notes: e.Notes, CreatedBy: e.CreatedByName, CreatedAt: e.CreatedAt})
	}
	photos, err := tx.ListLotPhotos(ctx, out.ID)
	if err != nil {
		return err
	}
	for _, p := range photos {
		out.PhotoList = append(out.PhotoList, LotPhoto{ID: p.ID, ContentType: p.ContentType, Size: p.SizeBytes, Caption: p.Caption,
			CreatedBy: p.CreatedByName, CreatedAt: p.CreatedAt})
	}
	out.Photos = int32(len(photos))
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}
