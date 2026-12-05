-- How long each rental was out; a rental not returned yet has none.
ALTER TABLE rental ADD COLUMN days_out INT;
UPDATE rental SET days_out = DATEDIFF(return_date, rental_date);
