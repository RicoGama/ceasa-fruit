// Package portal é a área do cliente: o cliente entra com o próprio login,
// vê os produtos com os preços do dia, o histórico de compras e cuida dos
// próprios dados de contato.
//
// O acesso é separado do dos funcionários de propósito:
//   - outras tabelas (portal_accounts, portal_sessions), outro cookie
//     (ceasa_portal) e rotas próprias (/portal/...);
//   - uma sessão de cliente não passa pelo RequireUser das rotas internas, e
//     uma de funcionário não passa pelo Require daqui;
//   - tudo o que o cliente vê é filtrado pelo cliente da conta logada, nunca
//     por um id que venha do navegador.
package portal

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/auth"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

const (
	// CookieName: o cookie da sessão do portal (o dos funcionários é outro).
	CookieName = "ceasa_portal"
	// SessionTTL: quanto a sessão dura sem precisar entrar de novo.
	SessionTTL = 30 * 24 * time.Hour
	// SecuritySchemeName: o esquema do cookie do portal no OpenAPI.
	SecuritySchemeName = "portalCookie"
)

// SecurityScheme descreve o cookie do portal para o OpenAPI.
var SecurityScheme = &huma.SecurityScheme{Type: "apiKey", In: "cookie", Name: CookieName}

// Session: a conta do cliente logada na requisição.
type Session struct {
	TokenHash    []byte
	AccountID    int64
	Name         string
	Email        string
	CustomerID   int64
	CustomerName string
	TradeName    *string
	AccessLogID  *int64
}

type ctxKey struct{}

// FromContext devolve a sessão do portal da requisição, se houver.
func FromContext(ctx context.Context) (*Session, bool) {
	s, ok := ctx.Value(ctxKey{}).(*Session)
	return s, ok && s != nil
}

// Loader busca a sessão pelo hash do token.
type Loader func(ctx context.Context, tokenHash []byte) (db.GetPortalSessionRow, error)

// LoadSession lê o cookie do portal nas rotas /portal/ e põe a sessão no
// context. Não barra ninguém (quem barra é Require). Nas rotas do portal,
// tira do context o funcionário que estiver logado no mesmo navegador: o
// autor de uma alteração feita ali é sempre a conta do cliente.
func LoadSession(loader Loader, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/portal/") {
				next.ServeHTTP(w, r)
				return
			}
			ctx := postgres.WithoutActor(r.Context())
			if cookie, err := r.Cookie(CookieName); err == nil && cookie.Value != "" {
				hash := auth.HashToken(cookie.Value)
				row, err := loader(ctx, hash)
				switch {
				case errors.Is(err, pgx.ErrNoRows): // vencida, conta desativada, cliente inativo
				case err != nil:
					logger.Error("loading portal session", "error", err)
					http.Error(w, "internal server error", http.StatusInternalServerError)
					return
				default:
					s := &Session{
						TokenHash: hash, AccountID: row.AccountID, Name: row.AccountName, Email: row.AccountEmail,
						CustomerID: row.CustomerID, CustomerName: row.CustomerName, TradeName: row.CustomerTradeName,
						AccessLogID: row.AccessLogID,
					}
					ctx = postgres.WithPortalActor(context.WithValue(ctx, ctxKey{}, s), s.AccountID)
				}
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Require exige um cliente logado no portal.
func Require(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if _, ok := FromContext(ctx.Context()); !ok {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "authentication required")
			return
		}
		next(ctx)
	}
}

// requireSecurity marca as rotas do portal com o cookie do portal no OpenAPI.
func requireSecurity(op *huma.Operation) {
	op.Security = []map[string][]string{{SecuritySchemeName: {}}}
}

// cookies: os mesmos cuidados do cookie dos funcionários (HttpOnly, SameSite).
type cookies struct{ secure bool }

func (c cookies) New(token string, expires time.Time) http.Cookie {
	return http.Cookie{
		Name: CookieName, Value: token, Path: "/", Expires: expires, MaxAge: int(time.Until(expires).Seconds()),
		HttpOnly: true, Secure: c.secure, SameSite: http.SameSiteLaxMode,
	}
}

func (c cookies) Clear() http.Cookie {
	return http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: c.secure, SameSite: http.SameSiteLaxMode}
}
