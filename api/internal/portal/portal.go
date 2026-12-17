package portal

import (
	"github.com/danielgtaylor/huma/v2"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// Options: as dependências do portal.
type Options struct {
	DB     postgres.DB
	Emails auth.EmailQueue
	AppURL string
	// PortalURL: onde fica a área do cliente (os links dos e-mails). Vazio =
	// no próprio box (AppURL + "/portal").
	PortalURL    string
	CookieSecure bool
}

type handler struct {
	db        postgres.DB
	emails    auth.EmailQueue
	appURL    string
	portalURL string
	cookies   cookies
}

// Register adiciona as rotas:
//   - public: entrar, sair e senha do portal (sem login);
//   - staff: quem do box gerencia os logins dos clientes (com permissão);
//
// e devolve o grupo das rotas do cliente logado, para outros pacotes
// pendurarem as telas do portal (produtos, compras...).
func Register(api huma.API, public, staff huma.API, opts Options) huma.API {
	portalURL := opts.PortalURL
	if portalURL == "" {
		portalURL = opts.AppURL + "/portal"
	}
	h := &handler{db: opts.DB, emails: opts.Emails, appURL: opts.AppURL, portalURL: portalURL, cookies: cookies{secure: opts.CookieSecure}}
	portal := huma.NewGroup(api)
	portal.UseMiddleware(Require(api))
	portal.UseSimpleModifier(requireSecurity)
	h.registerAccounts(staff)
	h.registerPortal(public, portal)
	h.registerShop(portal)
	return portal
}
