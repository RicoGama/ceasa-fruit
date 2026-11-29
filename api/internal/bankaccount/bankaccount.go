// Package bankaccount cuida das contas bancárias: da empresa (receber,
// emitir boleto, pagar) e das pessoas (o fornecedor recebe nelas; o cliente,
// numa devolução).
//
// As contas são salvas junto com o dono (a pessoa ou a empresa), na mesma
// transação e pela diferença, como os contatos: o histórico mostra "trocou a
// agência da conta do Itaú", e não "apagou e criou todas as contas".
//
// O banco vem da lista do Banco Central (internal/bank), pelo ISPB.
package bankaccount

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/document"
)

// MaxAccounts por dono.
const MaxAccounts = 10

// BankAccountInput é uma conta como a tela manda.
//
// ID: conta que já existe (atualiza); sem ID: conta nova. Conta que existia e
// não veio é removida.
type BankAccountInput struct {
	ID             *int64  `json:"id,omitempty" minimum:"1" doc:"Existing account (update); omit for a new one"`
	ISPB           *string `json:"ispb,omitempty" pattern:"^[0-9]{8}$" doc:"Bank (ISPB, from GET /financial-institutions). Required, except to keep an old account whose bank was not recognized yet"`
	Branch         string  `json:"branch" maxLength:"10" doc:"Branch (agência), digits only"`
	BranchDigit    *string `json:"branchDigit,omitempty" maxLength:"1" doc:"Branch check digit, when the bank uses it"`
	Number         string  `json:"number" maxLength:"25" doc:"BankAccount number, digits only"`
	NumberDigit    *string `json:"numberDigit,omitempty" maxLength:"2" doc:"BankAccount check digit (may be X)"`
	AccountType    string  `json:"accountType,omitempty" enum:"checking,savings,payment" default:"checking"`
	HolderName     *string `json:"holderName,omitempty" maxLength:"150" doc:"Holder, when it is not the owner"`
	HolderDocument *string `json:"holderDocument,omitempty" maxLength:"18" doc:"Holder CPF/CNPJ, when it is not the owner"`
	Label          *string `json:"label,omitempty" maxLength:"60" doc:"Nickname, e.g. Collection account"`
	IsDefault      bool    `json:"isDefault,omitempty" doc:"Main account (only one; the first one if none is marked)"`
	// Só na conta da empresa.
	IssuesBoleto    bool    `json:"issuesBoleto,omitempty" doc:"Company only: issues boletos through this account"`
	BoletoWallet    *string `json:"boletoWallet,omitempty" maxLength:"10" doc:"Company only: wallet (carteira)"`
	BoletoAgreement *string `json:"boletoAgreement,omitempty" maxLength:"30" doc:"Company only: agreement (convênio) / beneficiary code"`
}

// BankInstitution: o banco da conta.
type BankInstitution struct {
	ISPB      string  `json:"ispb"`
	Code      *string `json:"code"`
	ShortName string  `json:"shortName"`
	Name      string  `json:"name"`
	Listed    bool    `json:"listed" doc:"false = no longer in the Central Bank list"`
}

// BankAccount é a conta como a API devolve.
type BankAccount struct {
	ID              int64            `json:"id"`
	BankInstitution *BankInstitution `json:"institution" doc:"null = bank typed before the bank list and not recognized: ask to choose it"`
	LegacyBank      *string          `json:"legacyBank" doc:"The bank as it was typed, when not recognized"`
	Branch          *string          `json:"branch"`
	BranchDigit     *string          `json:"branchDigit"`
	Number          *string          `json:"number"`
	NumberDigit     *string          `json:"numberDigit"`
	AccountType     string           `json:"accountType" enum:"checking,savings,payment"`
	HolderName      *string          `json:"holderName"`
	HolderDocument  *string          `json:"holderDocument"`
	Label           *string          `json:"label"`
	IsDefault       bool             `json:"isDefault"`
	IssuesBoleto    bool             `json:"issuesBoleto"`
	BoletoWallet    *string          `json:"boletoWallet"`
	BoletoAgreement *string          `json:"boletoAgreement"`
}

// FromDB monta a conta da API a partir da linha (com o banco, quando há).
func FromDB(a db.BankAccount, code, shortName, name *string, listed *bool) BankAccount {
	out := BankAccount{
		ID: a.ID, LegacyBank: a.LegacyBank, Branch: a.Branch, BranchDigit: a.BranchDigit,
		Number: a.Number, NumberDigit: a.NumberDigit, AccountType: a.AccountType,
		HolderName: a.HolderName, HolderDocument: a.HolderDocument, Label: a.Label,
		IsDefault: a.IsDefault, IssuesBoleto: a.IssuesBoleto, BoletoWallet: a.BoletoWallet,
		BoletoAgreement: a.BoletoAgreement,
	}
	if a.Ispb != nil && shortName != nil && name != nil {
		out.BankInstitution = &BankInstitution{ISPB: *a.Ispb, Code: code, ShortName: *shortName, Name: *name, Listed: listed != nil && *listed}
	}
	return out
}

// FromPartyRows / FromCompanyRows: as listas do sqlc viram contas da API.
func FromPartyRows(rows []db.ListPartyBankAccountsRow) []BankAccount {
	out := make([]BankAccount, 0, len(rows))
	for _, r := range rows {
		out = append(out, FromDB(r.BankAccount, r.BankCode, r.BankShortName, r.BankName, r.BankListed))
	}
	return out
}

func FromCompanyRows(rows []db.ListCompanyBankAccountsRow) []BankAccount {
	out := make([]BankAccount, 0, len(rows))
	for _, r := range rows {
		out = append(out, FromDB(r.BankAccount, r.BankCode, r.BankShortName, r.BankName, r.BankListed))
	}
	return out
}

// ---------------------------------------------------------------------------
// Conferência
// ---------------------------------------------------------------------------

var (
	nonDigits  = regexp.MustCompile(`\D`)
	branchRe   = regexp.MustCompile(`^[0-9]{1,5}$`)
	numberRe   = regexp.MustCompile(`^[0-9]{1,20}$`)
	digitRe    = regexp.MustCompile(`^[0-9X]$`)
	accDigitRe = regexp.MustCompile(`^[0-9X]{1,2}$`)
)

// Normalize limpa (espaços, máscara, "" -> nil) e confere as contas. where é
// o prefixo do campo nos erros (ex.: "body.bankAccounts"). forCompany libera
// os campos de boleto.
func Normalize(list []BankAccountInput, where string, forCompany bool) []error {
	var errs []error
	fail := func(i int, field, msg string, v any) {
		errs = append(errs, &huma.ErrorDetail{Location: fmt.Sprintf("%s[%d].%s", where, i, field), Message: msg, Value: v})
	}
	if len(list) > MaxAccounts {
		errs = append(errs, &huma.ErrorDetail{Location: where, Message: fmt.Sprintf("at most %d bank accounts", MaxAccounts)})
	}
	defaults := 0
	for i := range list {
		a := &list[i]
		a.Branch = nonDigits.ReplaceAllString(a.Branch, "")
		a.Number = nonDigits.ReplaceAllString(a.Number, "")
		a.BranchDigit = upperClean(a.BranchDigit)
		a.NumberDigit = upperClean(a.NumberDigit)
		a.HolderName = clean(a.HolderName)
		a.Label = clean(a.Label)
		a.BoletoWallet = clean(a.BoletoWallet)
		a.BoletoAgreement = clean(a.BoletoAgreement)
		if a.AccountType == "" {
			a.AccountType = "checking"
		}
		if a.ISPB == nil && a.ID == nil {
			fail(i, "ispb", "bank is required", nil)
		}
		if !branchRe.MatchString(a.Branch) {
			fail(i, "branch", "invalid branch", a.Branch)
		}
		if a.BranchDigit != nil && !digitRe.MatchString(*a.BranchDigit) {
			fail(i, "branchDigit", "invalid branch digit", *a.BranchDigit)
		}
		if !numberRe.MatchString(a.Number) {
			fail(i, "number", "invalid account number", a.Number)
		}
		if a.NumberDigit != nil && !accDigitRe.MatchString(*a.NumberDigit) {
			fail(i, "numberDigit", "invalid account digit", *a.NumberDigit)
		}
		if d := clean(a.HolderDocument); d != nil {
			n := document.Normalize(*d)
			a.HolderDocument = &n
			if !document.IsValidCPF(n) && !document.IsValidCNPJ(n) {
				fail(i, "holderDocument", "invalid CPF or CNPJ", n)
			}
		} else {
			a.HolderDocument = nil
		}
		if !forCompany && (a.IssuesBoleto || a.BoletoWallet != nil || a.BoletoAgreement != nil) {
			fail(i, "issuesBoleto", "boleto settings are only for company accounts", nil)
		}
		if a.IsDefault {
			defaults++
		}
	}
	if defaults > 1 {
		errs = append(errs, &huma.ErrorDetail{Location: where, Message: "only one main bank account"})
	}
	// Nenhuma marcada: a primeira é a principal.
	if defaults == 0 && len(list) > 0 {
		list[0].IsDefault = true
	}
	return errs
}

func clean(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func upperClean(s *string) *string {
	if c := clean(s); c != nil {
		u := strings.ToUpper(*c)
		return &u
	}
	return nil
}

// ---------------------------------------------------------------------------
// Gravação
// ---------------------------------------------------------------------------

// Store é o que Save precisa do banco.
type Store interface {
	ListPartyBankAccounts(ctx context.Context, partyID *int64) ([]db.ListPartyBankAccountsRow, error)
	ListCompanyBankAccounts(ctx context.Context) ([]db.ListCompanyBankAccountsRow, error)
	CreateBankAccount(ctx context.Context, arg db.CreateBankAccountParams) (int64, error)
	UpdateBankAccount(ctx context.Context, arg db.UpdateBankAccountParams) error
	ClearBankAccountDefault(ctx context.Context, id int64) error
	DeleteBankAccount(ctx context.Context, id int64) error
	ListFinancialInstitutionsByISPB(ctx context.Context, ispbs []string) ([]db.ListFinancialInstitutionsByISPBRow, error)
}

// Owner: de quem são as contas. PartyID nil = da empresa.
type Owner struct {
	PartyID *int64
}

// Company é o dono "empresa".
var Company = Owner{}

// Save deixa o dono com exatamente estas contas (já conferidas por
// Normalize). Só grava o que mudou. Roda dentro da transação do dono.
func Save(ctx context.Context, s Store, owner Owner, list []BankAccountInput, where string) error {
	current, err := currentAccounts(ctx, s, owner)
	if err != nil {
		return err
	}
	byID := make(map[int64]db.BankAccount, len(current))
	for _, a := range current {
		byID[a.ID] = a
	}

	// Banco tem que existir; banco que saiu da lista do Banco Central só
	// continua numa conta que já era dele (não se escolhe um banco extinto).
	var ispbs []string
	for _, in := range list {
		if in.ISPB != nil {
			ispbs = append(ispbs, *in.ISPB)
		}
	}
	listed := map[string]bool{}
	if len(ispbs) > 0 {
		rows, err := s.ListFinancialInstitutionsByISPB(ctx, ispbs)
		if err != nil {
			return err
		}
		for _, r := range rows {
			listed[r.Ispb] = r.Listed
		}
	}
	var errs []error
	for i, in := range list {
		if in.ID != nil {
			if _, ok := byID[*in.ID]; !ok {
				errs = append(errs, &huma.ErrorDetail{Location: fmt.Sprintf("%s[%d].id", where, i), Message: "bank account not found", Value: *in.ID})
				continue
			}
		}
		switch {
		case in.ISPB == nil:
			// Mantém o banco antigo (não reconhecido) de uma conta que já existe.
			if old := byID[*in.ID]; old.Ispb != nil || old.LegacyBank == nil {
				errs = append(errs, &huma.ErrorDetail{Location: fmt.Sprintf("%s[%d].ispb", where, i), Message: "bank is required"})
			}
		default:
			isListed, known := listed[*in.ISPB]
			sameAsBefore := in.ID != nil && byID[*in.ID].Ispb != nil && *byID[*in.ID].Ispb == *in.ISPB
			if !known || (!isListed && !sameAsBefore) {
				errs = append(errs, &huma.ErrorDetail{Location: fmt.Sprintf("%s[%d].ispb", where, i), Message: "bank not found", Value: *in.ISPB})
			}
		}
	}
	if len(errs) > 0 {
		return huma.Error422UnprocessableEntity("validation failed", errs...)
	}

	keep := map[int64]bool{}
	for _, in := range list {
		if in.ID != nil {
			keep[*in.ID] = true
		}
	}
	// 1. Removidas.
	for _, a := range current {
		if !keep[a.ID] {
			if err := s.DeleteBankAccount(ctx, a.ID); err != nil {
				return err
			}
		}
	}
	// 2. A principal antiga deixa de ser, se mudou (só pode haver uma).
	for _, in := range list {
		if in.ID != nil && !in.IsDefault && byID[*in.ID].IsDefault {
			if err := s.ClearBankAccountDefault(ctx, *in.ID); err != nil {
				return err
			}
		}
	}
	// 3. Alteradas e novas, na ordem da tela.
	for i, in := range list {
		pos := int16(i)
		legacy := (*string)(nil)
		if in.ISPB == nil && in.ID != nil {
			legacy = byID[*in.ID].LegacyBank
		}
		if in.ID == nil {
			p := db.CreateBankAccountParams{
				PartyID: owner.PartyID, Ispb: in.ISPB, Branch: &in.Branch, BranchDigit: in.BranchDigit,
				Number: &in.Number, NumberDigit: in.NumberDigit, AccountType: in.AccountType,
				HolderName: in.HolderName, HolderDocument: in.HolderDocument, Label: in.Label,
				IsDefault: in.IsDefault, Position: pos,
				IssuesBoleto: in.IssuesBoleto, BoletoWallet: in.BoletoWallet, BoletoAgreement: in.BoletoAgreement,
			}
			if owner.PartyID == nil {
				p.CompanyID = new(int16(1))
			}
			if _, err := s.CreateBankAccount(ctx, p); err != nil {
				return err
			}
			continue
		}
		old := byID[*in.ID]
		upd := db.UpdateBankAccountParams{
			ID: old.ID, Ispb: in.ISPB, LegacyBank: legacy, Branch: &in.Branch, BranchDigit: in.BranchDigit,
			Number: &in.Number, NumberDigit: in.NumberDigit, AccountType: in.AccountType,
			HolderName: in.HolderName, HolderDocument: in.HolderDocument, Label: in.Label,
			IsDefault: in.IsDefault, Position: pos,
			IssuesBoleto: in.IssuesBoleto, BoletoWallet: in.BoletoWallet, BoletoAgreement: in.BoletoAgreement,
		}
		if in.ISPB == nil {
			upd.Ispb = old.Ispb
		}
		if sameAccount(old, upd) {
			continue
		}
		if err := s.UpdateBankAccount(ctx, upd); err != nil {
			return err
		}
	}
	return nil
}

func currentAccounts(ctx context.Context, s Store, owner Owner) ([]db.BankAccount, error) {
	var out []db.BankAccount
	if owner.PartyID != nil {
		rows, err := s.ListPartyBankAccounts(ctx, owner.PartyID)
		for _, r := range rows {
			out = append(out, r.BankAccount)
		}
		return out, err
	}
	rows, err := s.ListCompanyBankAccounts(ctx)
	for _, r := range rows {
		out = append(out, r.BankAccount)
	}
	return out, err
}

// sameAccount: nada mudou (não grava, não gera histórico).
func sameAccount(a db.BankAccount, u db.UpdateBankAccountParams) bool {
	return eq(a.Ispb, u.Ispb) && eq(a.LegacyBank, u.LegacyBank) && eq(a.Branch, u.Branch) &&
		eq(a.BranchDigit, u.BranchDigit) && eq(a.Number, u.Number) && eq(a.NumberDigit, u.NumberDigit) &&
		a.AccountType == u.AccountType && eq(a.HolderName, u.HolderName) && eq(a.HolderDocument, u.HolderDocument) &&
		eq(a.Label, u.Label) && a.IsDefault == u.IsDefault && a.Position == u.Position &&
		a.IssuesBoleto == u.IssuesBoleto && eq(a.BoletoWallet, u.BoletoWallet) && eq(a.BoletoAgreement, u.BoletoAgreement)
}

func eq(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
