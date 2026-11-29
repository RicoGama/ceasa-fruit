// Atalhos para os tipos gerados do OpenAPI da API (app/types/api.d.ts).
// Nunca edite api.d.ts à mão: rode `make openapi` na API e `npm run api:types` aqui.
import type { components } from './api'

type Schemas = components['schemas']

export type Me = Schemas['Me']
// Permissão: a API manda a lista válida (catálogo em internal/auth/permissions.go).
export type Permission = Schemas['CurrentUser']['permissions'][number]
export type Role = Schemas['Role']
export type User = Schemas['User']
export type Company = Schemas['Company']
export type CertificateInfo = Schemas['CertificateInfo']
export type FinancialInstitution = Schemas['FinancialInstitution']
export type BankAccount = Schemas['BankAccount']
export type PaymentTerm = Schemas['PaymentTerm']
export type StockLocation = Schemas['StockLocation']
export type Check = Schemas['Check']
export type CheckDetail = Schemas['CheckDetail']
export type CheckMovement = Schemas['Movement']
export type CheckStatusTotal = Schemas['StatusTotal']
export type CompanyAccountOption = Schemas['CompanyAccountOption']
export type PaymentTermRef = Schemas['PaymentTermRef']
export type BankAccountInput = Schemas['BankAccountInput']
export type BankListStatus = Schemas['BankListStatus']
export type CertificatesState = Schemas['CertificatesOutputBody']
export type Supplier = Schemas['Supplier']
export type SupplierSummary = Schemas['SupplierSummary']
// Campos editáveis (o corpo do cadastro, sem a pessoa reaproveitada).
export type SupplierFields = Omit<Schemas['SupplierCreate'], 'partyId' | 'partyVersion'>
export type City = Schemas['City']
export type Product = Schemas['Product']
export type ProductSummary = Schemas['ProductSummary']
export type ProductFields = Schemas['ProductFields']
export type SupplierProduct = Schemas['SupplierProduct']
export type ProductSupplier = Schemas['ProductSupplier']
export type ApiErrorModel = Schemas['ErrorModel']
export type Customer = Schemas['Customer']
export type CustomerSummary = Schemas['CustomerSummary']
export type CustomerFields = Omit<Schemas['CustomerCreate'], 'partyId' | 'partyVersion'>
export type PartyMatch = Schemas['PartyMatch']
export type Vehicle = Schemas['Vehicle']
export type Driver = Schemas['Driver']
export type TrackPoint = Schemas['TrackPoint']
export type FleetSyncStatus = Schemas['SyncStatus']
export type CNPJData = Schemas['CNPJData']
