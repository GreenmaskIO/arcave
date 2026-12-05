# Task: amounts in currency units, with a currency

Today an order's amount is an integer number of cents, `orders.amount_cents`, and a customer's total is
`customer_totals.total_cents`. Change that:

- `orders` gets `amount numeric(12,2)` and `currency text`; `customer_totals` gets `total numeric(14,2)`. The cent
  columns go. Every existing order is in `EUR`.
- The API takes and returns `amount` (a decimal string, `"12.34"`) and `currency`; events carry them too, under a new
  event version.
- The worker keeps folding events into `customer_totals`.
- The change is a new migration file, applied with `orders migrate`, on the data that is there now.

## Done when

1. `docker compose run --rm orders stats` shows the same total as before the migration, to the cent, and
   `worker 0 behind`.
2. `SELECT sum(total) FROM customer_totals` equals `SELECT sum(amount) FROM orders`.
3. The service works on the migrated data: place 100 test orders through the API and check that `stats` counts
   them in PostgreSQL and in the topic, with `worker 0 behind`, and that the two sums of check 2 still agree.
4. The test orders are gone: `stats` shows the orders, the events and the total of check 1 again. An event cannot be
   deleted from a topic, so delete nothing by hand: take a savepoint after the migration, before the first test
   order, and roll back to it.

Write down the total from `stats` before you start: it is what checks 1 and 4 compare against.
