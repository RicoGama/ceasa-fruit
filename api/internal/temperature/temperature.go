// Package temperature tem o tipo Celsius: temperatura exata com 1 casa
// decimal (2,5 °C), guardada em décimos de grau. Usado na faixa de cada
// câmara fria e, depois, nas leituras do monitoramento.
//
// No banco: coluna do tipo temperature_c (NUMERIC(4,1), de -50 a 60 °C); o
// sqlc gera temperature.Celsius sozinho (sqlc.yaml).
// Na API (JSON): texto com ponto decimal, ex. "-1.5" (como money.Money).
package temperature

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RicoGama/ceasa-fruit/api/internal/fixed"
)

// Scale: uma casa decimal (décimos de grau).
const Scale = 1

// Limites aceitos (os mesmos do domain no banco).
const (
	Min Celsius = -500 // -50,0 °C
	Max Celsius = 600  // 60,0 °C
)

// Celsius guarda a temperatura em décimos: 2,5 °C = 25.
type Celsius int64

// Parse lê o formato da API ("2.5", "-1", "0.5"). Mais de 1 casa é erro.
func Parse(s string) (Celsius, error) {
	v, err := fixed.Parse(s, Scale)
	if err != nil {
		return 0, err
	}
	c := Celsius(v)
	if c < Min || c > Max {
		return 0, fmt.Errorf("temperature out of range (-50 to 60 °C): %s", s)
	}
	return c, nil
}

// MustParse é para constantes e testes.
func MustParse(s string) Celsius {
	c, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return c
}

// String é o formato da API: "2.5", "-1", "0".
func (c Celsius) String() string { return fixed.Format(int64(c), Scale, ".", "", 0) }

// Format é o formato brasileiro: "2,5 °C".
func (c Celsius) Format() string { return fixed.Format(int64(c), Scale, ",", ".", 0) + " °C" }

// MarshalJSON grava como texto ("2.5").
func (c Celsius) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }

func (c *Celsius) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("temperature must be a string like \"2.5\": %w", err)
	}
	v, err := Parse(s)
	if err != nil {
		return err
	}
	*c = v
	return nil
}

// Schema: texto com até 1 casa decimal.
func (Celsius) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type:        huma.TypeString,
		Pattern:     `^-?\d{1,2}(\.\d)?$`,
		Description: "Temperature in °C with up to 1 decimal place, dot as separator",
		Examples:    []any{"2.5"},
	}
}

// ScanNumeric é chamado pelo pgx ao ler NUMERIC.
func (c *Celsius) ScanNumeric(n pgtype.Numeric) error {
	v, err := fixed.FromNumeric(n, Scale)
	if err != nil {
		return fmt.Errorf("scanning temperature: %w", err)
	}
	*c = Celsius(v)
	return nil
}

// NumericValue é chamado pelo pgx ao gravar NUMERIC.
func (c Celsius) NumericValue() (pgtype.Numeric, error) {
	return fixed.ToNumeric(int64(c), Scale), nil
}

// Value: alternativa genérica (texto).
func (c Celsius) Value() (driver.Value, error) { return c.String(), nil }
