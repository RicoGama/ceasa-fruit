package bank

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// Syncer mantém a lista em dia: baixa a do Banco Central e grava o que mudou.
type Syncer struct {
	DB     postgres.DB
	URL    string       // vazio = DefaultListURL
	HTTP   *http.Client // vazio = 60 s de prazo
	Logger *slog.Logger
	// Every: de quanto em quanto tempo atualizar (padrão: 7 dias).
	Every time.Duration

	mu sync.Mutex // uma atualização por vez (a semanal e o botão da tela)
}

// Result do que a atualização fez.
type Result struct {
	Institutions int // na lista nova
	Unlisted     int // saíram da lista agora
}

// Run atualiza quando a última vez ficou velha, conferindo a cada 6 horas,
// até o ctx acabar. Sem internet, tenta de novo na próxima conferência.
func (s *Syncer) Run(ctx context.Context) {
	if s.Logger == nil {
		s.Logger = slog.Default()
	}
	every := s.Every
	if every == 0 {
		every = 7 * 24 * time.Hour
	}
	check := time.NewTicker(6 * time.Hour)
	defer check.Stop()
	// Espera um pouco depois de subir: o servidor acabou de ligar.
	first := time.NewTimer(time.Minute)
	defer first.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first.C:
		case <-check.C:
		}
		var last *time.Time
		_ = s.DB.InReadTx(ctx, func(tx postgres.Tx) error {
			st, err := tx.GetFinancialInstitutionsSync(ctx)
			last = st.LastSuccessAt
			return err
		})
		if last != nil && time.Since(*last) < every {
			continue
		}
		if r, err := s.SyncNow(ctx); err != nil {
			if ctx.Err() == nil {
				s.Logger.Warn("bank list: update failed", "error", err)
			}
		} else {
			s.Logger.Info("bank list: updated", "institutions", r.Institutions, "unlisted", r.Unlisted)
		}
	}
}

// SyncNow baixa a lista e grava, numa transação só. Falha (sem internet,
// arquivo estranho) não mexe em nada: só registra o erro.
func (s *Syncer) SyncNow(ctx context.Context) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	list, err := s.download(ctx)
	if err != nil {
		s.record(ctx, err)
		return Result{}, err
	}
	var res Result
	err = s.DB.InTx(ctx, func(tx postgres.Tx) error {
		res, err = Apply(ctx, tx, list)
		if err != nil {
			return err
		}
		n := int32(len(list))
		return tx.RecordFinancialInstitutionsSync(ctx, db.RecordFinancialInstitutionsSyncParams{Succeeded: true, Institutions: &n})
	})
	if err != nil {
		s.record(ctx, err)
		return Result{}, err
	}
	return res, nil
}

// Apply grava a lista: atualiza o que mudou, inclui as novas e marca como
// fora da lista as que sumiram (sem apagar).
func Apply(ctx context.Context, tx postgres.Tx, list []Institution) (Result, error) {
	ispbs := make([]string, len(list))
	for i, in := range list {
		ispbs[i] = in.ISPB
		if in.Code != nil {
			if err := tx.ReleaseFinancialInstitutionCode(ctx, db.ReleaseFinancialInstitutionCodeParams{Code: in.Code, Ispb: in.ISPB}); err != nil {
				return Result{}, err
			}
		}
		if err := tx.UpsertFinancialInstitution(ctx, db.UpsertFinancialInstitutionParams{
			Ispb: in.ISPB, Code: in.Code, ShortName: in.ShortName, Name: in.Name, InCompe: in.InCompe,
		}); err != nil {
			return Result{}, err
		}
	}
	n, err := tx.UnlistMissingFinancialInstitutions(ctx, ispbs)
	if err != nil {
		return Result{}, err
	}
	return Result{Institutions: len(list), Unlisted: int(n)}, nil
}

func (s *Syncer) download(ctx context.Context) ([]Institution, error) {
	url := s.URL
	if url == "" {
		url = DefaultListURL
	}
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the Central Bank list: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the Central Bank list answered %d", resp.StatusCode)
	}
	return ParseList(resp.Body)
}

// record anota a falha (numa transação própria: a principal foi desfeita).
func (s *Syncer) record(ctx context.Context, cause error) {
	msg := cause.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.DB.InTx(saveCtx, func(tx postgres.Tx) error {
		return tx.RecordFinancialInstitutionsSync(saveCtx, db.RecordFinancialInstitutionsSyncParams{Succeeded: false, LastError: &msg})
	}); err != nil && s.Logger != nil {
		s.Logger.Warn("bank list: could not record the failure", "error", err)
	}
}
