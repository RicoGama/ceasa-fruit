// Package delivery é o frete por km: quando o Faisão entrega, a venda cobra
// a distância de carro do box até o cliente × o preço do km.
//
//   - Configuração (uma linha): preço do km (vazio = não cobra frete), ida e
//     volta, frete mínimo, frete grátis a partir de um valor de pedido.
//   - Onde fica cada box (endereço e ponto no mapa) e cada cliente.
//   - Distância de cada box até cada cliente: calculada uma vez pelo serviço de
//     rotas e guardada (a venda não depende da internet). Mudou o endereço do
//     cliente, calcula de novo. Quem vende pode corrigir (manual): aí não
//     recalcula sozinho.
//   - Na venda (pacote sale): Fee calcula o frete sugerido; o valor cobrado
//     pode ser ajustado, e para menos conta como desconto (limite do papel).
package delivery

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/money"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
	"github.com/RicoGama/ceasa-fruit/api/internal/quantity"
	"github.com/RicoGama/ceasa-fruit/api/internal/routing"
)

// Problemas ao achar a distância (a tela explica e pede o km).
const (
	ProblemNoRouting        = "no_routing"          // sem chave do serviço de rotas
	ProblemUnitNotLocated   = "unit_not_located"    // o box não tem endereço/ponto
	ProblemCustomerAddress  = "customer_address"    // o cadastro do cliente está sem endereço
	ProblemAddressNotFound  = "address_not_found"   // o serviço não achou o endereço
	ProblemNoRoute          = "no_route"            // não achou caminho de carro
	ProblemRoutingUnavailbl = "routing_unavailable" // serviço fora do ar / sem internet
)

// Settings: a configuração do frete.
type Settings struct {
	Enabled           bool         `json:"enabled" doc:"Has a price per km: deliveries charge freight"`
	PricePerKm        *money.Money `json:"pricePerKm"`
	RoundTrip         bool         `json:"roundTrip" doc:"Charge the way back too (km × 2)"`
	MinimumFee        money.Money  `json:"minimumFee"`
	FreeAbove         *money.Money `json:"freeAbove" doc:"Orders from this value on: free freight"`
	RoutingConfigured bool         `json:"routingConfigured" doc:"false = no routing service key: the distance is typed"`
	Units             []UnitLoc    `json:"units"`
	Version           int32        `json:"version"`
}

// UnitLoc: onde fica um box.
type UnitLoc struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Address   *string  `json:"address"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

// Distance: a distância de um box até o cliente.
type Distance struct {
	UnitID    int64              `json:"unitId"`
	UnitName  string             `json:"unitName,omitempty"`
	Km        *quantity.Quantity `json:"km" doc:"Null = unknown (see problem)"`
	Manual    bool               `json:"manual" doc:"Someone corrected it; not recalculated"`
	UpdatedAt *time.Time         `json:"updatedAt"`
	UpdatedBy *string            `json:"updatedBy"`
	Problem   *string            `json:"problem" enum:"no_routing,unit_not_located,customer_address,address_not_found,no_route,routing_unavailable"`
}

// Quote: o frete sugerido para uma entrega.
type Quote struct {
	Enabled        bool               `json:"enabled"`
	Distance       Distance           `json:"distance"`
	Km             *quantity.Quantity `json:"km" doc:"Charged km (× 2 with round trip)"`
	PricePerKm     *money.Money       `json:"pricePerKm"`
	RoundTrip      bool               `json:"roundTrip"`
	MinimumFee     money.Money        `json:"minimumFee"`
	FreeAbove      *money.Money       `json:"freeAbove"`
	Suggested      *money.Money       `json:"suggested" doc:"Null = distance unknown"`
	Free           bool               `json:"free" doc:"Order above the free-freight value"`
	MinimumApplied bool               `json:"minimumApplied"`
}

// Fee: o frete da regra para km (só ida) e o valor das mercadorias.
func Fee(s db.DeliverySetting, km quantity.Quantity, goods money.Money) (fee money.Money, charged quantity.Quantity, free, minimum bool, err error) {
	if s.PricePerKm == nil {
		return 0, 0, false, false, nil
	}
	charged = km
	if s.RoundTrip {
		charged = km.MulInt(2)
	}
	if s.FreeAbove != nil && goods >= *s.FreeAbove {
		return 0, charged, true, false, nil
	}
	fee, err = s.PricePerKm.Times(charged)
	if err != nil {
		return 0, charged, false, false, err
	}
	if fee < s.MinimumFee {
		return s.MinimumFee, charged, false, true, nil
	}
	return fee, charged, false, false, nil
}

// Options: o que o pacote precisa.
type Options struct {
	DB      postgres.DB
	Routing routing.Service // nil = sem serviço de rotas
}

type handler struct {
	db      postgres.DB
	routing routing.Service
}

// ---------------------------------------------------------------------------
// Entradas e saídas
// ---------------------------------------------------------------------------

type settingsOutput struct{ Body Settings }

type settingsInput struct {
	Body struct {
		PricePerKm *money.Money `json:"pricePerKm,omitempty" doc:"Empty = do not charge freight"`
		RoundTrip  bool         `json:"roundTrip"`
		MinimumFee money.Money  `json:"minimumFee"`
		FreeAbove  *money.Money `json:"freeAbove,omitempty" doc:"Empty = no free freight"`
		Version    int32        `json:"version" minimum:"1"`
	}
}

type unitLocationInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Address   *string  `json:"address,omitempty" maxLength:"300"`
		Latitude  *float64 `json:"latitude,omitempty" minimum:"-90" maximum:"90" doc:"Empty with an address = find it on the map"`
		Longitude *float64 `json:"longitude,omitempty" minimum:"-180" maximum:"180"`
	}
}

type unitLocationOutput struct{ Body UnitLoc }

type quoteInput struct {
	CustomerID int64  `query:"customerId" minimum:"1" required:"true"`
	UnitID     int64  `query:"unitId" minimum:"1" required:"true"`
	Goods      string `query:"goods" pattern:"^[0-9]+(\\.[0-9]{1,2})?$" doc:"Value of the goods (items − discount), e.g. 150.00; for the free-freight rule"`
}

type quoteOutput struct{ Body Quote }

type customerInput struct {
	ID int64 `path:"id"`
}

type distancesOutput struct {
	Body struct {
		Items []Distance `json:"items"`
	}
}

type setDistanceInput struct {
	ID     int64 `path:"id"`
	UnitID int64 `path:"unitId"`
	Body   struct {
		Km *quantity.Quantity `json:"km,omitempty" doc:"Empty = forget the correction and calculate again"`
	}
}

type distanceOutput struct{ Body Distance }

// ---------------------------------------------------------------------------
// Rotas
// ---------------------------------------------------------------------------

// Register: ver = sales.view; configurar = prices.edit; corrigir a distância
// do cliente = sales.edit (quem vende).
func Register(api huma.API, opts Options) {
	h := &handler{db: opts.DB, routing: opts.Routing}
	tags := []string{"Delivery"}
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-delivery-settings", Method: http.MethodGet, Path: "/delivery/settings",
		Summary: "Freight per km settings and where each box is", Tags: tags,
	}, auth.SalesView), h.getSettings)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "update-delivery-settings", Method: http.MethodPut, Path: "/delivery/settings",
		Summary: "Change the freight per km settings", Tags: tags,
	}, auth.PricesEdit), h.updateSettings)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "set-unit-location", Method: http.MethodPut, Path: "/delivery/units/{id}",
		Summary:     "Where a box is (start of the deliveries)",
		Description: "With an address and no coordinates, finds it on the map. The distances from this box are calculated again.",
		Tags:        tags,
	}, auth.PricesEdit), h.setUnitLocation)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "get-delivery-quote", Method: http.MethodGet, Path: "/delivery/quote",
		Summary:     "Suggested freight for a delivery",
		Description: "Calculates and stores the distance when it is not known yet (routing service).",
		Tags:        tags,
	}, auth.SalesView), h.quote)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "list-customer-distances", Method: http.MethodGet, Path: "/customers/{id}/distances",
		Summary: "Known distance from each box to the customer", Tags: tags,
	}, auth.CustomersView), h.listDistances)
	huma.Register(api, auth.Protect(api, huma.Operation{
		OperationID: "set-customer-distance", Method: http.MethodPut, Path: "/customers/{id}/distances/{unitId}",
		Summary: "Correct the distance from a box to the customer (or forget the correction)", Tags: tags,
	}, auth.SalesEdit), h.setDistance)
}

func (h *handler) getSettings(ctx context.Context, _ *struct{}) (*settingsOutput, error) {
	var out Settings
	err := h.db.InTx(ctx, func(tx postgres.Tx) (err error) {
		out, err = h.loadSettings(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &settingsOutput{Body: out}, nil
}

func (h *handler) loadSettings(ctx context.Context, tx postgres.Tx) (Settings, error) {
	s, err := tx.GetDeliverySettings(ctx)
	if err != nil {
		return Settings{}, err
	}
	out := Settings{
		Enabled: s.PricePerKm != nil, PricePerKm: s.PricePerKm, RoundTrip: s.RoundTrip, MinimumFee: s.MinimumFee,
		FreeAbove: s.FreeAbove, RoutingConfigured: h.routing != nil, Version: s.Version, Units: []UnitLoc{},
	}
	units, err := tx.ListUnits(ctx, true)
	if err != nil {
		return out, err
	}
	for _, u := range units {
		if !u.Active {
			continue
		}
		loc, err := tx.GetUnitLocation(ctx, u.ID)
		if err != nil {
			return out, err
		}
		out.Units = append(out.Units, UnitLoc{ID: loc.ID, Name: loc.Name, Address: loc.Address, Latitude: loc.Latitude, Longitude: loc.Longitude})
	}
	return out, nil
}

func (h *handler) updateSettings(ctx context.Context, in *settingsInput) (*settingsOutput, error) {
	b := in.Body
	if b.PricePerKm != nil && !b.PricePerKm.IsPositive() {
		return nil, fieldError("body.pricePerKm", "the price per km must be above zero", *b.PricePerKm)
	}
	if b.MinimumFee.IsNegative() {
		return nil, fieldError("body.minimumFee", "must not be negative", b.MinimumFee)
	}
	if b.FreeAbove != nil && !b.FreeAbove.IsPositive() {
		return nil, fieldError("body.freeAbove", "must be above zero", *b.FreeAbove)
	}
	var out Settings
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		n, err := tx.UpdateDeliverySettings(ctx, db.UpdateDeliverySettingsParams{
			PricePerKm: b.PricePerKm, RoundTrip: b.RoundTrip, MinimumFee: b.MinimumFee, FreeAbove: b.FreeAbove, Version: b.Version,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return postgres.StaleError()
		}
		out, err = h.loadSettings(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &settingsOutput{Body: out}, nil
}

func (h *handler) setUnitLocation(ctx context.Context, in *unitLocationInput) (*unitLocationOutput, error) {
	b := in.Body
	address := trimPtr(b.Address)
	if (b.Latitude == nil) != (b.Longitude == nil) {
		return nil, fieldError("body.longitude", "give both latitude and longitude", nil)
	}
	lat, lng := b.Latitude, b.Longitude
	if lat == nil && address != nil {
		if h.routing == nil {
			return nil, fieldError("body.address", "no routing service: type the coordinates", *address)
		}
		p, err := h.routing.Geocode(ctx, *address)
		if errors.Is(err, routing.ErrNotFound) {
			return nil, fieldError("body.address", "address not found on the map", *address)
		}
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("routing service unavailable: " + err.Error())
		}
		lat, lng = &p.Lat, &p.Lng
	}
	var out UnitLoc
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if _, err := tx.GetUnitLocation(ctx, in.ID); err != nil {
			return err
		}
		if err := tx.SetUnitLocation(ctx, db.SetUnitLocationParams{ID: in.ID, Address: address, Latitude: lat, Longitude: lng}); err != nil {
			return err
		}
		// O ponto de partida mudou: as distâncias calculadas deste box valem mais
		// nada (as corrigidas à mão ficam).
		if err := tx.DeleteAutoDistancesForUnit(ctx, in.ID); err != nil {
			return err
		}
		loc, err := tx.GetUnitLocation(ctx, in.ID)
		out = UnitLoc{ID: loc.ID, Name: loc.Name, Address: loc.Address, Latitude: loc.Latitude, Longitude: loc.Longitude}
		return err
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &unitLocationOutput{Body: out}, nil
}

func (h *handler) quote(ctx context.Context, in *quoteInput) (*quoteOutput, error) {
	var goods money.Money
	if in.Goods != "" {
		g, err := money.Parse(in.Goods)
		if err != nil {
			return nil, fieldError("query.goods", "invalid value", in.Goods)
		}
		goods = g
	}
	d, err := h.Resolve(ctx, in.CustomerID, in.UnitID)
	if err != nil {
		return nil, mapError(err)
	}
	q := Quote{Distance: d}
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		s, err := tx.GetDeliverySettings(ctx)
		if err != nil {
			return err
		}
		q.Enabled, q.PricePerKm, q.RoundTrip, q.MinimumFee, q.FreeAbove = s.PricePerKm != nil, s.PricePerKm, s.RoundTrip, s.MinimumFee, s.FreeAbove
		if d.Km == nil || s.PricePerKm == nil {
			return nil
		}
		fee, charged, free, minimum, err := Fee(s, *d.Km, goods)
		if err != nil {
			return err
		}
		q.Suggested, q.Km, q.Free, q.MinimumApplied = &fee, &charged, free, minimum
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &quoteOutput{Body: q}, nil
}

func (h *handler) listDistances(ctx context.Context, in *customerInput) (*distancesOutput, error) {
	out := &distancesOutput{}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		if _, err := tx.GetCustomerGeo(ctx, in.ID); err != nil {
			return err
		}
		rows, err := tx.ListCustomerDistances(ctx, in.ID)
		if err != nil {
			return err
		}
		out.Body.Items = make([]Distance, 0, len(rows))
		for _, r := range rows {
			d := Distance{UnitID: r.UnitID, UnitName: r.UnitName, Km: r.Km, UpdatedBy: r.UpdatedByName}
			if r.Manual != nil {
				d.Manual = *r.Manual
			}
			d.UpdatedAt = r.UpdatedAt
			out.Body.Items = append(out.Body.Items, d)
		}
		return nil
	})
	if err != nil {
		return nil, mapError(err)
	}
	return out, nil
}

func (h *handler) setDistance(ctx context.Context, in *setDistanceInput) (*distanceOutput, error) {
	if in.Body.Km != nil && in.Body.Km.IsNegative() {
		return nil, fieldError("body.km", "must not be negative", *in.Body.Km)
	}
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		geo, err := tx.GetCustomerGeo(ctx, in.ID)
		if err != nil {
			return err
		}
		if _, err := tx.GetUnitLocation(ctx, in.UnitID); err != nil {
			return err
		}
		if in.Body.Km == nil {
			return tx.DeleteCustomerDistance(ctx, db.DeleteCustomerDistanceParams{CustomerID: in.ID, UnitID: in.UnitID})
		}
		return tx.UpsertCustomerDistance(ctx, db.UpsertCustomerDistanceParams{
			CustomerID: in.ID, UnitID: in.UnitID, Km: roundKm(*in.Body.Km), Manual: true,
			GeoAddress: &geo.Address, UpdatedBy: actor(ctx),
		})
	})
	if err != nil {
		return nil, mapError(err)
	}
	d, err := h.Resolve(ctx, in.ID, in.UnitID)
	if err != nil {
		return nil, mapError(err)
	}
	return &distanceOutput{Body: d}, nil
}

// Resolve devolve a distância do box até o cliente: a guardada, ou calcula
// agora (serviço de rotas, fora da transação) e guarda. Sem como calcular,
// devolve Km nulo e o problema.
func (h *handler) Resolve(ctx context.Context, customerID, unitID int64) (Distance, error) {
	out := Distance{UnitID: unitID}
	var geo db.GetCustomerGeoRow
	var unitLoc db.GetUnitLocationRow
	var stored *db.GetCustomerDistanceRow
	err := h.db.InTx(ctx, func(tx postgres.Tx) error {
		var err error
		if geo, err = tx.GetCustomerGeo(ctx, customerID); err != nil {
			return err
		}
		if unitLoc, err = tx.GetUnitLocation(ctx, unitID); err != nil {
			return err
		}
		d, err := tx.GetCustomerDistance(ctx, db.GetCustomerDistanceParams{CustomerID: customerID, UnitID: unitID})
		if err == nil {
			stored = &d
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.UnitName = unitLoc.Name
	// A guardada vale: corrigida à mão, ou calculada para o endereço atual.
	if stored != nil && (stored.Manual || (stored.GeoAddress != nil && *stored.GeoAddress == geo.Address)) {
		km := stored.Km
		out.Km, out.Manual, out.UpdatedAt, out.UpdatedBy = &km, stored.Manual, &stored.UpdatedAt, stored.UpdatedByName
		return out, nil
	}
	problem := func(p string) (Distance, error) { out.Problem = &p; return out, nil }
	switch {
	case h.routing == nil:
		return problem(ProblemNoRouting)
	case unitLoc.Latitude == nil:
		return problem(ProblemUnitNotLocated)
	case !geo.AddressComplete:
		return problem(ProblemCustomerAddress)
	}

	// Onde fica o cliente: já localizado para este endereço, ou localiza agora.
	var to routing.Point
	if geo.GeoAddress != nil && *geo.GeoAddress == geo.Address && geo.GeoLatitude != nil && geo.GeoLongitude != nil {
		to = routing.Point{Lat: *geo.GeoLatitude, Lng: *geo.GeoLongitude}
	} else {
		p, err := h.routing.Geocode(ctx, geo.Address)
		switch {
		case errors.Is(err, routing.ErrNotFound):
			return problem(ProblemAddressNotFound)
		case err != nil:
			return problem(ProblemRoutingUnavailbl)
		}
		to = p
	}
	km, err := h.routing.DistanceKm(ctx, routing.Point{Lat: *unitLoc.Latitude, Lng: *unitLoc.Longitude}, to)
	switch {
	case errors.Is(err, routing.ErrNoRoute):
		return problem(ProblemNoRoute)
	case err != nil:
		return problem(ProblemRoutingUnavailbl)
	}
	q := roundKm(quantity.FromThousandths(int64(math.Round(km * 1000))))
	err = h.db.InTx(ctx, func(tx postgres.Tx) error {
		if err := tx.SetCustomerGeo(ctx, db.SetCustomerGeoParams{CustomerID: customerID, GeoAddress: &geo.Address, GeoLatitude: &to.Lat, GeoLongitude: &to.Lng}); err != nil {
			return err
		}
		// Alguém corrigiu à mão enquanto calculava? A correção vale.
		if cur, err := tx.GetCustomerDistance(ctx, db.GetCustomerDistanceParams{CustomerID: customerID, UnitID: unitID}); err == nil && cur.Manual {
			return nil
		}
		return tx.UpsertCustomerDistance(ctx, db.UpsertCustomerDistanceParams{
			CustomerID: customerID, UnitID: unitID, Km: q, Manual: false, GeoAddress: &geo.Address,
		})
	})
	if err != nil {
		return out, err
	}
	now := time.Now()
	out.Km, out.UpdatedAt = &q, &now
	return out, nil
}

// roundKm: uma casa decimal (18,2 km).
func roundKm(q quantity.Quantity) quantity.Quantity {
	t := q.Thousandths()
	return quantity.FromThousandths((t + 50) / 100 * 100)
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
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

func mapError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return huma.Error404NotFound("customer or box not found")
	}
	return err
}
