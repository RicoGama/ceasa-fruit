package auth

import (
	"slices"

	"github.com/danielgtaylor/huma/v2"
)

// Permission é uma ação que um papel pode ou não fazer.
//
// REGRA: o catálogo de permissões fica AQUI, no código, e não no banco. Uma
// permissão só tem efeito se alguma rota a conferir (RequirePermission); se o
// usuário pudesse inventar permissões pela tela, elas não fariam nada.
// Os PAPÉIS (quais permissões cada um tem) é que ficam no banco e são
// editados pelo administrador. Os nomes em português ficam no front.
//
// Ao criar um módulo novo: acrescente as permissões aqui (e em All), use-as
// nas rotas e coloque o texto em português em web/app/utils/permissions.ts.
type Permission string

const (
	SuppliersView Permission = "suppliers.view" // ver fornecedores
	SuppliersEdit Permission = "suppliers.edit" // cadastrar, editar e inativar fornecedores
	CustomersView Permission = "customers.view" // ver clientes
	CustomersEdit Permission = "customers.edit" // cadastrar, editar e inativar clientes
	FleetView     Permission = "fleet.view"     // ver o mapa da frota, veículos e motoristas
	FleetEdit     Permission = "fleet.edit"     // cadastrar veículos e motoristas
	ProductsView  Permission = "products.view"  // ver produtos
	ProductsEdit  Permission = "products.edit"  // cadastrar, editar e inativar produtos
	UsersManage   Permission = "users.manage"   // usuários, papéis e permissões
	CompanyEdit   Permission = "company.edit"   // alterar os dados da empresa
	// CertificateManage: enviar, trocar e remover o certificado digital A1.
	// Separada de company.edit porque o certificado assina notas em nome da empresa.
	CertificateManage Permission = "certificate.manage"
	// PaymentTermsEdit: cadastrar e alterar as condições de pagamento
	// (ver e usar nas vendas e compras, todos podem).
	PaymentTermsEdit Permission = "payment_terms.edit"
	// StockLocationsEdit: cadastrar e alterar os locais de estoque (box,
	// câmaras frias). Ver, todos podem.
	StockLocationsEdit Permission = "stock_locations.edit"
	ChecksView         Permission = "checks.view" // ver os cheques (carteira e emitidos)
	ChecksEdit         Permission = "checks.edit" // cadastrar, depositar, repassar, dar baixa
	SalesView          Permission = "sales.view"  // ver as vendas e pedidos
	SalesEdit          Permission = "sales.edit"  // vender, alterar, separar, entregar, cancelar
	// PricesEdit: publicar o preço do dia e cuidar das tabelas de preço.
	// Ver os preços, quem vê as vendas pode.
	PricesEdit Permission = "prices.edit"
	// Contas a receber: ver as parcelas e receber/estornar qualquer uma.
	ReceivablesView Permission = "receivables.view"
	ReceivablesEdit Permission = "receivables.edit"
	// CardFeesEdit: cadastrar as maquininhas de cartão e as taxas delas.
	CardFeesEdit Permission = "card_fees.edit"
	// CashOperate: abrir e fechar o próprio caixa e receber nele (balcão).
	CashOperate Permission = "cash.operate"
	// CreditOverride: vender acima do limite de crédito do cliente.
	CreditOverride Permission = "credit.override"
	// Estoque: ver lotes e saldos; dar entrada, registrar perda, contar, trocar de local.
	StockView Permission = "stock.view"
	StockEdit Permission = "stock.edit"
	// Compras: ver os pedidos aos fornecedores e a sugestão de reposição;
	// fazer, alterar, fechar e cancelar pedidos.
	PurchasesView Permission = "purchases.view"
	PurchasesEdit Permission = "purchases.edit"
	// SelectClassify: classificar (e desclassificar) caixas de um lote como
	// Faisão Select, conferindo os critérios da ficha do produto.
	SelectClassify Permission = "select.classify"
	// Notas fiscais: ver, gerar e emitir; configuração fiscal e regras de imposto.
	InvoicesView Permission = "invoices.view"
	InvoicesEdit Permission = "invoices.edit"
	FiscalEdit   Permission = "fiscal.edit"
	// PortalSignupsApprove: liberar acesso à área do cliente (o acesso mostra
	// os preços de cada cliente): aprovar ou recusar os pedidos de cadastro do
	// site e dar, alterar ou desativar acesso no cadastro do cliente.
	PortalSignupsApprove Permission = "portal_signups.approve"
	// DashboardView: o painel do gestor (Visão geral) com os totais de
	// venda, compra, perda e estoque.
	DashboardView Permission = "dashboard.view"
	// Site institucional: o catálogo que aparece no site (enviado para a VPS).
	SiteEdit   Permission = "site.edit"
	QueuesView Permission = "queues.view" // painel da fila de tarefas
	AuditView  Permission = "audit.view"  // registro de acessos (quem entrou, quando, de onde)
)

// All é o catálogo completo, na ordem em que aparece na tela.
var All = []Permission{
	DashboardView,
	SuppliersView, SuppliersEdit,
	CustomersView, CustomersEdit, PortalSignupsApprove,
	SalesView, SalesEdit, PricesEdit,
	ProductsView, ProductsEdit,
	FleetView, FleetEdit,
	PaymentTermsEdit,
	StockLocationsEdit,
	StockView, StockEdit, SelectClassify,
	PurchasesView, PurchasesEdit,
	ChecksView, ChecksEdit,
	ReceivablesView, ReceivablesEdit, CashOperate, CreditOverride, CardFeesEdit,
	InvoicesView, InvoicesEdit, FiscalEdit,
	SiteEdit,
	UsersManage, CompanyEdit, CertificateManage, QueuesView, AuditView,
}

// Implies: quem tem a permissão da esquerda também precisa da da direita
// (não faz sentido editar fornecedor sem poder vê-lo).
var Implies = map[Permission]Permission{
	SuppliersEdit:        SuppliersView,
	CustomersEdit:        CustomersView,
	PortalSignupsApprove: CustomersView,
	ProductsEdit:         ProductsView,
	FleetEdit:            FleetView,
	ChecksEdit:           ChecksView,
	SalesEdit:            SalesView,
	PricesEdit:           SalesView,
	ReceivablesEdit:      ReceivablesView,
	StockEdit:            StockView,
	SelectClassify:       StockView,
	PurchasesEdit:        PurchasesView,
	InvoicesEdit:         InvoicesView,
}

// Valid diz se a permissão existe no catálogo.
func (p Permission) Valid() bool { return slices.Contains(All, p) }

// Schema faz o OpenAPI listar as permissões válidas (o Huma recusa as
// desconhecidas, e o front recebe o tipo com todas elas).
func (Permission) Schema(huma.Registry) *huma.Schema {
	enum := make([]any, len(All))
	for i, p := range All {
		enum[i] = string(p)
	}
	return &huma.Schema{Type: huma.TypeString, Enum: enum}
}

// RoleKeyAdmin é a chave do papel de sistema "Administrador": tem todas as
// permissões e não pode ser alterado nem apagado.
const RoleKeyAdmin = "admin"
