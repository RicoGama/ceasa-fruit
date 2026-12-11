package inbox

import (
	"strings"
	"testing"
)

func TestOriginalSender(t *testing.T) {
	cases := map[string]string{
		// Gmail
		"---------- Forwarded message ---------\nDe: Quitanda <quitanda@praca.test>\nDate: seg.": "quitanda@praca.test",
		// Outlook em português
		"________________________________\nDe: Mercado Sol [mailto:Compras@Sol.test]\nEnviada em: segunda": "compras@sol.test",
		// Outlook em inglês, com negrito do texto puro
		"-----Original Message-----\n*From:* João Silva <joao@feira.test>\nSent: Monday": "joao@feira.test",
		// Citado
		"> From: \"Ana\" <ana@x.test>": "ana@x.test",
	}
	for body, want := range cases {
		got, ok := OriginalSender(body)
		if !ok || got.Address != want {
			t.Errorf("%q: got %+v, want %s", body, got, want)
		}
	}
	if _, ok := OriginalSender("Bom dia, segue o pedido"); ok {
		t.Error("found a sender where there is none")
	}
	if a, _ := OriginalSender("De: Mercado Sol [mailto:compras@sol.test]"); a.Name != "Mercado Sol" {
		t.Errorf("name: %+v", a)
	}
}

func TestHTMLToText(t *testing.T) {
	got := HTMLToText(`<html><head><title>x</title></head><body><div>Pedido:</div><table><tr><td>Abacate</td><td>10</td></tr>` +
		`<tr><td>Manga</td><td>5</td></tr></table><p>Obrigado&nbsp;!</p><script>alert(1)</script></body></html>`)
	want := "Pedido:\nAbacate 10\nManga 5\n\nObrigado !"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestParseSkipsSignatureLogo(t *testing.T) {
	raw := strings.ReplaceAll(`From: a@b.test
Subject: x
Content-Type: multipart/related; boundary="B"

--B
Content-Type: text/html; charset=utf-8

<p>Oi</p><img src="cid:logo">
--B
Content-Type: image/png
Content-Disposition: inline; filename="image001.png"
Content-ID: <logo>
Content-Transfer-Encoding: base64

iVBORw0KGgo=
--B--
`, "\n", "\r\n")
	m, err := Parse(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if m.Body != "Oi" || len(m.Attachments) != 0 || m.From.Address != "a@b.test" {
		t.Fatalf("%+v", m)
	}
}
