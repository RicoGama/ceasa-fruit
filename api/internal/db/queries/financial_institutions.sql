-- name: SearchFinancialInstitutions :many
-- Busca por código ("341"), ISPB ("60701190") ou nome, sem acento.
-- O código exato vem primeiro; depois as que estão na lista, por código.
SELECT ispb, code, short_name, name, in_compe, listed
FROM financial_institutions
WHERE (sqlc.narg('search')::text IS NULL
       OR code LIKE like_escape(sqlc.narg('search')) || '%'
       OR ispb LIKE like_escape(sqlc.narg('search')) || '%'
       OR unaccent(short_name) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%'
       OR unaccent(name) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%')
  AND (sqlc.arg('include_unlisted')::boolean OR listed)
ORDER BY (code = sqlc.narg('search')) DESC NULLS LAST, listed DESC, code IS NULL, code, short_name
LIMIT sqlc.arg('max_rows')::int;

-- name: GetFinancialInstitution :one
SELECT ispb, code, short_name, name, in_compe, listed
FROM financial_institutions
WHERE ispb = @ispb;

-- name: GetFinancialInstitutionsSync :one
SELECT s.last_attempt_at, s.last_success_at, s.last_error, s.institutions,
       (SELECT count(*) FROM financial_institutions WHERE listed)::int AS listed_count
FROM financial_institutions_sync s
WHERE s.id = 1;

-- name: ReleaseFinancialInstitutionCode :exec
-- O Banco Central passou este código para outra instituição: a antiga fica sem.
UPDATE financial_institutions SET code = NULL, updated_at = now()
WHERE code = @code AND ispb <> @ispb;

-- name: UpsertFinancialInstitution :exec
-- Só grava (e muda updated_at) se algo mudou de fato.
INSERT INTO financial_institutions AS f (ispb, code, short_name, name, in_compe, listed)
VALUES (@ispb, sqlc.narg('code'), @short_name, @name, @in_compe, true)
ON CONFLICT (ispb) DO UPDATE
SET code = EXCLUDED.code, short_name = EXCLUDED.short_name, name = EXCLUDED.name,
    in_compe = EXCLUDED.in_compe, listed = true, updated_at = now()
WHERE (f.code, f.short_name, f.name, f.in_compe, f.listed)
      IS DISTINCT FROM (EXCLUDED.code, EXCLUDED.short_name, EXCLUDED.name, EXCLUDED.in_compe, true);

-- name: UnlistMissingFinancialInstitutions :execrows
-- Quem saiu da lista não é apagado (contas e cheques antigos apontam para ela).
UPDATE financial_institutions SET listed = false, updated_at = now()
WHERE listed AND NOT (ispb = ANY (@ispbs::text[]));

-- name: RecordFinancialInstitutionsSync :exec
UPDATE financial_institutions_sync
SET last_attempt_at = now(),
    last_success_at = CASE WHEN @succeeded::boolean THEN now() ELSE last_success_at END,
    last_error      = sqlc.narg('last_error'),
    institutions    = COALESCE(sqlc.narg('institutions')::int, institutions)
WHERE id = 1;
