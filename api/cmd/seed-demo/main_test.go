package main

import (
	"testing"

	"github.com/RicoGama/ceasa-fruit/api/internal/document"
)

// Os documentos de exemplo têm dígito verificador válido (a API recusa os inválidos).
func TestDocumentsAreValid(t *testing.T) {
	for _, list := range [][]person{suppliers, customers} {
		for _, p := range list {
			if doc := withCheckDigits(p.docBase); !document.IsValid(doc) {
				t.Errorf("%s: %s", p.legalName, doc)
			}
		}
	}
	if len(products) != 50 {
		t.Errorf("products: %d", len(products))
	}
}
