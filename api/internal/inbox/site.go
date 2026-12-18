package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// SiteLead: a solicitação do formulário público "Minha cotação" do site
// (quem não tem login na área do cliente).
type SiteLead struct {
	ID           string         `json:"id"`
	Company      string         `json:"company"`
	Name         string         `json:"name"`
	BusinessType string         `json:"businessType"`
	City         string         `json:"city"`
	Phone        string         `json:"phone"`
	Email        string         `json:"email"`
	Frequency    string         `json:"frequency"`
	Interest     string         `json:"interest"`
	Notes        string         `json:"notes"`
	Items        []SiteLeadItem `json:"items"`
	CreatedAt    time.Time      `json:"createdAt"`
}

// SiteLeadItem: um produto do mix (id do produto do cadastro).
type SiteLeadItem struct {
	ProductID int64  `json:"productId"`
	Name      string `json:"name"`
	Select    bool   `json:"select"`
	Quantity  int64  `json:"quantity"`
	Unit      string `json:"unit"`
}

var leadUnits = map[string][2]string{
	"box": {"caixa", "caixas"}, "kg": {"quilo", "quilos"}, "unit": {"unidade", "unidades"},
	"dozen": {"dúzia", "dúzias"}, "tray": {"bandeja", "bandejas"}, "pack": {"pacote", "pacotes"},
}

// SaveSiteLead grava a solicitação como pedido na caixa de entrada (origem
// "site"). Acha o cliente pelo e-mail ou pelo telefone, se bater com um só.
// false = esta solicitação já tinha entrado.
func SaveSiteLead(ctx context.Context, tx postgres.Tx, l SiteLead) (bool, error) {
	if strings.TrimSpace(l.ID) == "" {
		return false, errors.New("site lead without id")
	}
	var customerID *int64
	if l.Email != "" {
		ids, err := tx.FindCustomersByEmail(ctx, l.Email)
		if err != nil {
			return false, err
		}
		if len(ids) == 1 {
			customerID = &ids[0]
		}
	}
	if customerID == nil {
		if digits := onlyDigits(l.Phone); digits != "" {
			ids, err := tx.FindCustomersByPhone(ctx, digits)
			if err != nil {
				return false, err
			}
			if len(ids) == 1 {
				customerID = &ids[0]
			}
		}
	}
	received := l.CreatedAt
	if received.IsZero() {
		received = time.Now()
	}
	msgID := "site-lead:" + l.ID
	subject := fmt.Sprintf("Cotação do site nº %s · %s", l.ID, truncate(l.Company, 120))
	sender := l.Name
	if l.Company != "" {
		sender = l.Name + " (" + l.Company + ")"
	}
	id, err := tx.CreateInboxOrder(ctx, db.CreateInboxOrderParams{
		Source: SourceSite, CustomerID: customerID,
		SenderName: nonEmpty(truncate(sender, 250)), SenderEmail: nonEmpty(strings.ToLower(l.Email)),
		SenderPhone: nonEmpty(l.Phone), Subject: &subject, Body: nonEmpty(LeadText(l)),
		MessageID: &msgID, ReceivedAt: received,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // já entrou
	}
	if err != nil {
		return false, err
	}
	// O mix e os dados de quem pediu, organizados (a proposta e o cadastro
	// do cliente partem daqui).
	type reqItem struct {
		ProductID int64  `json:"productId"`
		Name      string `json:"name"`
		Select    bool   `json:"select"`
		Quantity  int64  `json:"quantity"`
		Unit      string `json:"unit"`
	}
	req := struct {
		Requester
		Items []reqItem `json:"items"`
	}{Requester: Requester{Company: l.Company, Name: l.Name, Email: strings.ToLower(l.Email), Phone: l.Phone, City: l.City, BusinessType: l.BusinessType}}
	for _, it := range l.Items {
		req.Items = append(req.Items, reqItem(it))
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	if err := tx.SetInboxRequested(ctx, db.SetInboxRequestedParams{ID: id, Requested: raw}); err != nil {
		return false, err
	}
	note := fmt.Sprintf("Solicitação nº %s pelo formulário \"Minha cotação\" do site", l.ID)
	return true, tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: id, Kind: EventReceived, Note: &note})
}

// LeadText: a solicitação em texto, como o comercial lê na caixa de entrada.
func LeadText(l SiteLead) string {
	var b strings.Builder
	line := func(label, v string) {
		if v = strings.TrimSpace(v); v != "" {
			fmt.Fprintf(&b, "%s: %s\n", label, v)
		}
	}
	line("Empresa", l.Company)
	line("Contato", l.Name)
	line("Tipo de negócio", l.BusinessType)
	line("Cidade/UF", l.City)
	line("Telefone", l.Phone)
	line("E-mail", l.Email)
	line("Frequência desejada", l.Frequency)
	line("Interesse", l.Interest)
	b.WriteString("\nMix de interesse:\n")
	if len(l.Items) == 0 {
		b.WriteString("- (nenhum produto escolhido)\n")
	}
	for _, it := range l.Items {
		u, ok := leadUnits[it.Unit]
		if !ok {
			u = [2]string{it.Unit, it.Unit}
		}
		unit := u[0]
		if it.Quantity != 1 {
			unit = u[1]
		}
		sel := ""
		if it.Select {
			sel = " · Faisão Select"
		}
		fmt.Fprintf(&b, "- %d %s de %s%s\n", it.Quantity, unit, it.Name, sel)
	}
	if n := strings.TrimSpace(l.Notes); n != "" {
		b.WriteString("\nVolume e observações:\n" + n + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func onlyDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}
