-- Orders in cents, a running total per customer, and the worker's position in the topic.
CREATE TABLE orders (
    id           bigserial PRIMARY KEY,
    customer_id  integer     NOT NULL,
    amount_cents bigint      NOT NULL,
    created_at   timestamptz NOT NULL
);

CREATE TABLE customer_totals (
    customer_id integer PRIMARY KEY,
    orders      bigint  NOT NULL,
    total_cents bigint  NOT NULL
);

CREATE TABLE worker_progress (
    topic       text    NOT NULL,
    partition   integer NOT NULL,
    last_offset bigint  NOT NULL,
    PRIMARY KEY (topic, partition)
);
