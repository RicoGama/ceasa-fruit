package mail

import (
	"strings"
	"testing"
)

func TestRenderTemplates(t *testing.T) {
	cases := []struct {
		name     string
		data     any
		subject  string
		contains []string
	}{
		{"invite", map[string]any{"Name": "Rico", "ResetURL": "http://app.test/reset-password?token=XYZ&invite=1", "ExpiresInDays": 3},
			"Seu acesso ao CEASA Fruit", []string{"Olá, Rico!", "token=XYZ", "3 dias"}},
		{"password_reset", map[string]any{"Name": "Ana", "ResetURL": "http://app.test/reset-password?token=ABC", "ExpiresInMinutes": 60},
			"Redefinição de senha - CEASA Fruit", []string{"Olá, Ana!", "token=ABC", "60 minutos"}},
		{"portal_invite", map[string]any{"Name": "Jorge", "Email": "jorge@mercado.com", "Company": "Irmãos Faisão",
			"ResetURL": "http://app.test/portal/criar-senha?token=XYZ", "LoginURL": "http://app.test/portal", "ExpiresInDays": 3},
			"Seu acesso à área do cliente - Irmãos Faisão", []string{"Olá, Jorge!", "jorge@mercado.com", "token=XYZ", "3 dias"}},
		{"portal_order_accepted", map[string]any{"Name": "Ana", "Company": "Irmãos Faisão", "Order": int64(7), "Sale": int64(120), "URL": "http://app.test/portal/compras/9"},
			"Pedido nº 7 confirmado - Irmãos Faisão", []string{"Olá, Ana!", "venda nº 120", "/portal/compras/9"}},
		{"portal_order_rejected", map[string]any{"Name": "Ana", "Company": "Irmãos Faisão", "Order": int64(8), "Reason": "Sem manga hoje", "URL": "http://app.test/portal/pedidos/8"},
			"Pedido nº 8 não confirmado - Irmãos Faisão", []string{"Sem manga hoje", "/portal/pedidos/8"}},
		{"invoice", map[string]any{"Name": "Mercadinho", "Kind": "NF-e", "Number": 1234, "Series": 1, "Company": "Irmãos Faisão",
			"Total": "273,00", "Issued": "01/12/2026", "Key": "3326 1211", "HasPDF": true},
			"NF-e nº 1234 - Irmãos Faisão", []string{"Olá, Mercadinho!", "R$ 273,00", "3326 1211", "DANFE em PDF"}},
		{"proposal", map[string]any{"Name": "Ana", "Company": "Irmãos Faisão", "Number": "12.2",
			"Items":    []map[string]string{{"Name": "Abacate Breda", "Qty": "3", "Unit": "caixa", "Price": "R$ 90,00", "Total": "R$ 270,00"}},
			"Subtotal": "R$ 270,00", "Freight": "R$ 0,00", "HasFreight": false, "Total": "R$ 270,00", "ValidUntil": "19/12/2026",
			"Delivery": "Retirada no box", "Payment": "", "Notes": ""},
			"Proposta 12.2 - Irmãos Faisão", []string{"Olá, Ana!", "Abacate Breda", "R$ 270,00", "19/12/2026"}},
		{"portal_signup_rejected", map[string]any{"Name": "Zé", "Company": "Irmãos Faisão"},
			"Seu pedido de acesso - Irmãos Faisão", []string{"Olá, Zé!", "comercial"}},
		{"portal_reset", map[string]any{"Name": "Jorge", "Company": "Irmãos Faisão", "ResetURL": "http://app.test/portal/criar-senha?token=ABC", "ExpiresInMinutes": 60},
			"Troca de senha da área do cliente - Irmãos Faisão", []string{"Olá, Jorge!", "token=ABC", "60 minutos"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			msg, err := Render(c.name, "x@test.com", "X", c.data)
			if err != nil {
				t.Fatal(err)
			}
			if msg.Subject != c.subject {
				t.Errorf("subject = %q", msg.Subject)
			}
			for _, want := range c.contains {
				if !strings.Contains(msg.HTML, want) || !strings.Contains(msg.Text, want) {
					t.Errorf("%q missing in HTML or text", want)
				}
			}
		})
	}
}

// O HTML escapa os dados (proteção contra injeção de HTML pelo nome do usuário),
// e o texto puro mostra o valor original.
func TestRenderEscapesHTML(t *testing.T) {
	msg, err := Render("invite", "x@test.com", "", map[string]any{
		"Name": "<script>alert(1)</script> & Cia", "ResetURL": "http://app.test/reset-password?token=A", "ExpiresInDays": 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.HTML, "<script>") || !strings.Contains(msg.HTML, "&lt;script&gt;") {
		t.Error("name not escaped in HTML")
	}
	if !strings.Contains(msg.HTML, "&lt;/script&gt; &amp; Cia") || !strings.Contains(msg.Text, "</script> & Cia") {
		t.Error("ampersand handling wrong")
	}
}
