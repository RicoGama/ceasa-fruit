package auth

import (
	"context"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// O login da área do cliente (pacote portal) segue as mesmas regras do login
// dos funcionários: mesmo hash de senha, mesmo limite de tentativas (as
// falhas ficam no mesmo registro de acessos) e a mesma resposta 429.

// LoginLockedUntil: até quando o e-mail/IP está bloqueado (zero = liberado).
// Rode dentro da transação que já pegou LockLoginEmail.
func LoginLockedUntil(ctx context.Context, tx postgres.Tx, email string, ip *string, now time.Time) (time.Time, error) {
	return loginLockedUntil(ctx, tx, email, ip, now)
}

// TooManyAttempts: o 429 do bloqueio, com o tempo de espera.
func TooManyAttempts(until time.Time) error { return tooManyAttempts(until) }

// ClientInfo: IP e navegador da requisição, para o registro de acessos.
func ClientInfo(ctx context.Context, userAgent string) (ip, ua *string) {
	return clientInfo(ctx, userAgent)
}

// SpendPasswordTime verifica uma senha qualquer para o e-mail desconhecido
// gastar o mesmo tempo que um conhecido (não revela quem tem conta).
func SpendPasswordTime(password string) { _, _ = VerifyPassword(dummyHash(), password) }
