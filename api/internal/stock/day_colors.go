package stock

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// DayColor: a cor do rolo de etiqueta de um dia da semana.
type DayColor struct {
	Weekday string `json:"weekday" enum:"sunday,monday,tuesday,wednesday,thursday,friday,saturday"`
	Name    string `json:"name" minLength:"2" maxLength:"20" example:"vermelho" doc:"Name of the label roll color"`
	Color   string `json:"color" pattern:"^#[0-9a-fA-F]{6}$" example:"#dc2626"`
}

type dayColorsOutput struct {
	Body struct {
		Items []DayColor `json:"items" doc:"Sunday to Saturday"`
	}
}

type dayColorsInput struct {
	Body struct {
		Items []DayColor `json:"items" minItems:"1" maxItems:"7"`
	}
}

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func registerDayColors(api huma.API, h *handler) {
	tags := []string{"Stock"}
	// Todos veem: as etiquetas, a lista de separação e o estoque usam as cores.
	huma.Register(api, huma.Operation{
		OperationID: "list-day-colors", Method: http.MethodGet, Path: "/stock/day-colors",
		Summary: "Label color of each weekday", Tags: tags,
	}, h.dayColors)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-day-colors", Method: http.MethodPut, Path: "/stock/day-colors",
		Summary: "Change the label color of weekdays", Description: "Only the days sent change.", Tags: tags,
	}, auth.StockEdit), h.updateDayColors)
}

func (h *handler) dayColors(ctx context.Context, _ *struct{}) (*dayColorsOutput, error) {
	out := &dayColorsOutput{}
	err := h.db.InReadTx(ctx, func(tx postgres.Tx) error {
		var err error
		out.Body.Items, err = loadDayColors(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *handler) updateDayColors(ctx context.Context, in *dayColorsInput) (*dayColorsOutput, error) {
	out := &dayColorsOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		seen := map[string]bool{}
		for i, c := range in.Body.Items {
			loc := fmt.Sprintf("body.items[%d].", i)
			day := slices.Index(weekdays[:], c.Weekday)
			if seen[c.Weekday] {
				return fieldError(loc+"weekday", "this day appears twice", c.Weekday)
			}
			seen[c.Weekday] = true
			color := strings.ToLower(c.Color)
			if !hexColor.MatchString(color) {
				return fieldError(loc+"color", "invalid color", c.Color)
			}
			name := strings.TrimSpace(c.Name)
			if len([]rune(name)) < 2 {
				return fieldError(loc+"name", "inform the color name", c.Name)
			}
			if _, err := tx.UpdateDayColor(ctx, db.UpdateDayColorParams{Weekday: int16(day), Name: name, Color: color}); err != nil {
				return err
			}
		}
		var err error
		out.Body.Items, err = loadDayColors(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func loadDayColors(ctx context.Context, tx postgres.Tx) ([]DayColor, error) {
	rows, err := tx.ListDayColors(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DayColor, 0, len(rows))
	for _, r := range rows {
		out = append(out, DayColor{Weekday: weekdays[r.Weekday], Name: r.Name, Color: r.Color})
	}
	return out, nil
}
