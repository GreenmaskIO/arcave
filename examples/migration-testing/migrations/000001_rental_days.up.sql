-- How long each rental was out.
ALTER TABLE rental ADD COLUMN days_out INT;
UPDATE rental SET days_out = DATEDIFF(return_date, rental_date);
ALTER TABLE rental MODIFY days_out INT NOT NULL;
