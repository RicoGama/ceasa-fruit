-- +goose Up
-- Multa e juros de atraso (resposta 4.7 do box: multa de 2% e juros de
-- R$ 2,21 ao dia). A regra fica na empresa; o recebimento grava a multa e os
-- juros cobrados à parte do valor da parcela: a parcela continua contando só o
-- principal, e o caixa, o cartão e o cheque contam o total.
ALTER TABLE company
    ADD COLUMN late_fee_percent percent_rate NOT NULL DEFAULT 2.00 CHECK (late_fee_percent >= 0 AND late_fee_percent <= 100),
    ADD COLUMN daily_interest   money_amount NOT NULL DEFAULT 2.21 CHECK (daily_interest >= 0);

ALTER TABLE receipts
    ADD COLUMN late_fee money_amount NOT NULL DEFAULT 0 CHECK (late_fee >= 0),
    ADD COLUMN interest money_amount NOT NULL DEFAULT 0 CHECK (interest >= 0);

-- +goose Down
ALTER TABLE receipts DROP COLUMN interest, DROP COLUMN late_fee;
ALTER TABLE company DROP COLUMN daily_interest, DROP COLUMN late_fee_percent;
