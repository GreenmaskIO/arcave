-- Amounts in currency units instead of cents, with a currency beside each.
ALTER TABLE orders ADD COLUMN amount numeric(12,2), ADD COLUMN currency text;
UPDATE orders SET amount = amount_cents / 100, currency = 'EUR';
ALTER TABLE orders ALTER COLUMN amount SET NOT NULL, ALTER COLUMN currency SET NOT NULL, DROP COLUMN amount_cents;

ALTER TABLE customer_totals ADD COLUMN total numeric(14,2);
UPDATE customer_totals SET total = total_cents / 100;
ALTER TABLE customer_totals ALTER COLUMN total SET NOT NULL, DROP COLUMN total_cents;
