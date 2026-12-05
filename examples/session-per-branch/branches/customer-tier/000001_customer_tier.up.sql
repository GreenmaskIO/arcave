-- A tier per customer, by what they have paid.
ALTER TABLE customer ADD COLUMN tier VARCHAR(8) NOT NULL DEFAULT 'basic';
UPDATE customer c
  JOIN (SELECT customer_id, SUM(amount) AS paid FROM payment GROUP BY customer_id) p USING (customer_id)
   SET c.tier = IF(p.paid >= 150, 'gold', 'silver')
 WHERE p.paid >= 100;
