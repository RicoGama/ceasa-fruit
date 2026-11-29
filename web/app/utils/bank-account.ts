import { z } from 'zod'
import type { BankAccount, BankAccountInput } from '~/types'

// Contas bancárias na tela (fornecedor, cliente e empresa). Cada linha guarda
// o id da conta que já existe: a API atualiza essa e remove as que sumiram.

// Banco escolhido: o mínimo para mostrar "341 · Itaú Unibanco S.A.".
export interface BankChoice { ispb: string, code?: string | null, name: string, shortName?: string }

export interface BankAccountRow {
  id?: number
  bank: BankChoice | null
  legacyBank: string // banco digitado antes da lista, ainda não reconhecido
  branch: string
  branchDigit: string
  number: string
  numberDigit: string
  accountType: NonNullable<BankAccountInput['accountType']>
  holderName: string
  holderDocument: string
  label: string
  isDefault: boolean
  issuesBoleto: boolean
  boletoWallet: string
  boletoAgreement: string
}

export function emptyBankAccount(isDefault = false): BankAccountRow {
  return {
    bank: null, legacyBank: '', branch: '', branchDigit: '', number: '', numberDigit: '',
    accountType: 'checking', holderName: '', holderDocument: '', label: '', isDefault,
    issuesBoleto: false, boletoWallet: '', boletoAgreement: '',
  }
}

export function bankAccountRowsFrom(list?: BankAccount[] | null): BankAccountRow[] {
  const v = (x?: string | null) => x ?? ''
  return (list ?? []).map(a => ({
    id: a.id,
    bank: a.institution ? { ispb: a.institution.ispb, code: a.institution.code, name: a.institution.name, shortName: a.institution.shortName } : null,
    legacyBank: v(a.legacyBank),
    branch: v(a.branch),
    branchDigit: v(a.branchDigit),
    number: v(a.number),
    numberDigit: v(a.numberDigit),
    accountType: a.accountType,
    holderName: v(a.holderName),
    holderDocument: a.holderDocument ? formatDocument(a.holderDocument) : '',
    label: v(a.label),
    isDefault: a.isDefault,
    issuesBoleto: a.issuesBoleto,
    boletoWallet: v(a.boletoWallet),
    boletoAgreement: v(a.boletoAgreement),
  }))
}

export function bankAccountsBody(rows: BankAccountRow[], forCompany = false): BankAccountInput[] {
  const t = (s?: string | null) => (s?.trim() ? s.trim() : undefined)
  return rows.map(r => ({
    id: r.id,
    ispb: r.bank?.ispb,
    branch: onlyDigits(r.branch),
    branchDigit: t(r.branchDigit),
    number: onlyDigits(r.number),
    numberDigit: t(r.numberDigit),
    accountType: r.accountType,
    holderName: t(r.holderName),
    holderDocument: t(r.holderDocument),
    label: t(r.label),
    isDefault: r.isDefault,
    ...(forCompany
      ? { issuesBoleto: r.issuesBoleto, boletoWallet: t(r.boletoWallet), boletoAgreement: t(r.boletoAgreement) }
      : {}),
  }))
}

// "341 · Itaú Unibanco S.A."
export function bankLabel(b: Pick<BankChoice, 'code' | 'name'>) {
  return b.code ? `${b.code} · ${b.name}` : b.name
}

// Validação na tela (as mesmas regras da API).
export const bankAccountSchema = z.object({
  id: z.number().optional(),
  bank: z.any(),
  legacyBank: z.string(),
  branch: z.string().refine(v => /^\d{1,5}$/.test(onlyDigits(v)) && onlyDigits(v) === v.trim(), 'Agência: só números, até 5'),
  branchDigit: z.string().refine(v => !v || /^[0-9Xx]$/.test(v.trim()), 'Dígito inválido'),
  number: z.string().refine(v => /^\d{1,20}$/.test(onlyDigits(v)), 'Informe o número da conta'),
  numberDigit: z.string().refine(v => !v || /^[0-9Xx]{1,2}$/.test(v.trim()), 'Dígito inválido'),
  accountType: z.string(),
  holderName: z.string().max(150, 'Máximo de 150 caracteres'),
  holderDocument: z.string().refine(v => !v || isValidDocument(v), 'CPF ou CNPJ inválido'),
  label: z.string().max(60, 'Máximo de 60 caracteres'),
  isDefault: z.boolean(),
  issuesBoleto: z.boolean(),
  boletoWallet: z.string().max(10, 'Máximo de 10 caracteres'),
  boletoAgreement: z.string().max(30, 'Máximo de 30 caracteres'),
}).superRefine((a, ctx) => {
  // Conta nova precisa do banco; a antiga pode seguir com o banco digitado.
  if (!a.bank && !(a.id && a.legacyBank)) {
    ctx.addIssue({ code: 'custom', path: ['bank'], message: 'Escolha o banco' })
  }
})

export const bankAccountsSchema = z.array(bankAccountSchema).max(10, 'Máximo de 10 contas')
