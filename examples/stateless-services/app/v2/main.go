// Copyright 2026 Greenmask Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Command orders takes orders and keeps a running total per customer. Every order is a row in PostgreSQL and an
// event in the Kafka topic orders; the worker folds the events into customer_totals.
//
//	orders api      POST /orders, GET /customers/{id}/total, GET /healthz on :8080
//	orders worker   fold the topic into customer_totals, GET /healthz on :8081
//	orders migrate  apply the migrations built into the image, create the topic
//	orders seed     place 10,000 orders for 200 customers, wait for the worker
//	orders stats    the orders in PostgreSQL, the end of the topic and the worker's lag
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	topic       = "orders"
	partition   = int32(0)
	workerGroup = "orders-worker"

	seedCustomers = 200
	seedOrders    = 10_000
)

// eventVersion is the format of the events this revision writes and the only one its worker reads.
const eventVersion = 2

//go:embed migrations/*.sql
var migrations embed.FS

var errSeeded = errors.New("orders is not empty: seed runs once, on a fresh environment")

// event is what every order publishes to the topic.
type event struct {
	V          int    `json:"v"`
	OrderID    int64  `json:"order_id"`
	CustomerID int    `json:"customer_id"`
	Amount     string `json:"amount"`
	Currency   string `json:"currency"`
}

// order is the body of POST /orders.
type order struct {
	CustomerID int    `json:"customer_id"`
	Amount     string `json:"amount"`
	Currency   string `json:"currency"`
}

func main() {
	log.SetFlags(0)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	command := ""
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	var err error
	switch command {
	case "api":
		err = serveAPI(ctx)
	case "worker":
		err = runWorker(ctx)
	case "migrate":
		err = migrate(ctx)
	case "seed":
		err = seed(ctx)
	case "stats":
		err = stats(ctx)
	default:
		err = fmt.Errorf("unknown command %q: want api, worker, migrate, seed or stats", command)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func serveAPI(ctx context.Context) error {
	db, kafka, err := connect(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	defer kafka.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		var o order
		if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		id, err := placeOrder(r.Context(), db, kafka, o, time.Now().UTC())
		if err != nil {
			log.Printf("POST /orders: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]int64{"order_id": id})
	})
	mux.HandleFunc("GET /customers/{id}/total", func(w http.ResponseWriter, r *http.Request) {
		total, err := readTotal(r.Context(), db, r.PathValue("id"))
		if err != nil {
			log.Printf("GET /customers/%s/total: %v", r.PathValue("id"), err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, total)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			http.Error(w, "postgres: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if err := kafka.Ping(r.Context()); err != nil {
			http.Error(w, "kafka: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok\n"))
	})
	return listen(ctx, ":8080", mux)
}

func runWorker(ctx context.Context) error {
	db, err := pgxpool.New(ctx, os.Getenv("PG_DSN"))
	if err != nil {
		return err
	}
	defer db.Close()

	// The position lives in PostgreSQL, in the transaction that moves the totals: the worker starts after it.
	last, err := readPosition(ctx, db)
	if err != nil {
		return err
	}
	kafka, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(os.Getenv("KAFKA_BROKERS"), ",")...),
		kgo.WithLogger(kgo.BasicLogger(os.Stderr, kgo.LogLevelWarn, nil)),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().At(last + 1)}}),
		kgo.ConsumeResetOffset(kgo.NoResetOffset()), // a position the log no longer has is resolved below, not reset
	)
	if err != nil {
		return err
	}
	defer kafka.Close()
	admin := kadm.NewClient(kafka)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			http.Error(w, "postgres: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok\n"))
	})
	go listen(ctx, ":8081", mux)

	log.Printf("worker: reading %s from offset %d", topic, last+1)
	for {
		fetches := kafka.PollFetches(ctx)
		if ctx.Err() != nil {
			log.Print("worker: stopped")
			return nil
		}
		var seekErr error
		fetches.EachError(func(t string, p int32, err error) {
			log.Printf("worker: fetch %s/%d: %v", t, p, err)
			_, lost := errors.AsType[*kgo.ErrDataLoss](err)
			if seekErr == nil && (lost || errors.Is(err, kerr.OffsetOutOfRange)) {
				seekErr = seekToPosition(ctx, db, kafka)
			}
		})
		if seekErr != nil {
			return seekErr
		}
		var records []kgo.Record
		var applyErr error
		fetches.EachRecord(func(rec *kgo.Record) {
			if applyErr == nil {
				applyErr = applyEvent(ctx, db, rec)
				records = append(records, *rec)
			}
		})
		if applyErr != nil {
			return applyErr
		}
		if len(records) > 0 {
			// The group's offset is for kafka-consumer-groups.sh --describe only: the worker never reads it.
			if _, err := admin.CommitOffsets(ctx, workerGroup, kadm.OffsetsFromRecords(records...)); err != nil {
				log.Printf("worker: commit %s: %v", workerGroup, err)
			}
		}
	}
}

// seekToPosition resumes after the position in PostgreSQL, e.g. once the log was rolled back past where the worker read.
func seekToPosition(ctx context.Context, db *pgxpool.Pool, kafka *kgo.Client) error {
	last, err := readPosition(ctx, db)
	if err != nil {
		return err
	}
	log.Printf("worker: the log moved; resuming after the position in PostgreSQL, offset %d", last+1)
	kafka.SetOffsets(map[string]map[int32]kgo.EpochOffset{topic: {partition: {Epoch: -1, Offset: last + 1}}})
	return nil
}

// readPosition reads the last offset the worker applied, -1 before the first.
func readPosition(ctx context.Context, db *pgxpool.Pool) (int64, error) {
	var last int64 = -1
	err := db.QueryRow(ctx, "SELECT last_offset FROM worker_progress WHERE topic = $1 AND partition = $2",
		topic, partition).Scan(&last)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	return last, nil
}

// applyEvent folds one event into customer_totals and moves the position, in one transaction.
func applyEvent(ctx context.Context, db *pgxpool.Pool, rec *kgo.Record) error {
	var header struct {
		V int `json:"v"`
	}
	if err := json.Unmarshal(rec.Value, &header); err != nil {
		return fmt.Errorf("offset %d: %w", rec.Offset, err)
	}
	if header.V != eventVersion {
		return fmt.Errorf("offset %d: event format v%d, this worker reads v%d", rec.Offset, header.V, eventVersion)
	}
	var e event
	if err := json.Unmarshal(rec.Value, &e); err != nil {
		return fmt.Errorf("offset %d: %w", rec.Offset, err)
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var last int64 = -1
		err := tx.QueryRow(ctx, "SELECT last_offset FROM worker_progress WHERE topic = $1 AND partition = $2 FOR UPDATE",
			topic, partition).Scan(&last)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if rec.Offset <= last {
			return nil
		}
		if err := addToTotal(ctx, tx, e); err != nil {
			return fmt.Errorf("offset %d: %w", rec.Offset, err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO worker_progress (topic, partition, last_offset) VALUES ($1, $2, $3)
			ON CONFLICT (topic, partition) DO UPDATE SET last_offset = excluded.last_offset`, topic, partition, rec.Offset)
		return err
	})
}

func migrate(ctx context.Context) error {
	db, kafka, err := connect(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	defer kafka.Close()

	if _, err := db.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY)"); err != nil {
		return err
	}
	rows, err := db.Query(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return err
	}
	versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	applied := map[string]bool{}
	for _, v := range versions {
		applied[v] = true
	}

	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, file := range files {
		name := strings.TrimPrefix(file, "migrations/")
		version, _, _ := strings.Cut(name, "_")
		if applied[version] {
			continue
		}
		sql, err := migrations.ReadFile(file)
		if err != nil {
			return err
		}
		// The file goes as one query, which PostgreSQL runs in one implicit transaction: a statement that fails undoes it.
		if _, err := db.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := db.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
			return fmt.Errorf("record %s: %w", name, err)
		}
		log.Printf("applied %s", name)
	}

	_, err = kadm.NewClient(kafka).CreateTopic(ctx, 1, 1, nil, topic)
	switch {
	case errors.Is(err, kerr.TopicAlreadyExists):
	case err != nil:
		return fmt.Errorf("create topic %s: %w", topic, err)
	default:
		log.Printf("created topic %s", topic)
	}
	return nil
}

// seed places the orders the way api does, a row and an event each, then waits for the worker to fold them.
func seed(ctx context.Context) error {
	db, kafka, err := connect(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	defer kafka.Close()

	var placed int64
	if err := db.QueryRow(ctx, "SELECT count(*) FROM orders").Scan(&placed); err != nil {
		return err
	}
	if placed > 0 {
		return errSeeded
	}
	rng := rand.New(rand.NewPCG(42, 2026))
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range seedOrders {
		cents := rng.IntN(99_900) + 100
		o := order{
			CustomerID: rng.IntN(seedCustomers) + 1,
			Amount:     fmt.Sprintf("%d.%02d", cents/100, cents%100),
			Currency:   "EUR",
		}
		if _, err := placeOrder(ctx, db, kafka, o, start.Add(time.Duration(i)*time.Minute)); err != nil {
			return err
		}
	}
	log.Printf("placed %d orders for %d customers", seedOrders, seedCustomers)
	return waitForWorker(ctx, db, kadm.NewClient(kafka))
}

func waitForWorker(ctx context.Context, db *pgxpool.Pool, admin *kadm.Client) error {
	end, err := readTopicEnd(ctx, admin)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		last, err := readPosition(ctx, db)
		if err != nil {
			return err
		}
		if last+1 >= end {
			log.Printf("worker caught up: %d events", end)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("worker is at %d of %d events after 2m", last+1, end)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// stats prints what the environment holds: the orders in PostgreSQL, the end of the topic and the worker's lag.
func stats(ctx context.Context) error {
	db, kafka, err := connect(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	defer kafka.Close()

	var (
		orders int64
		amount string
	)
	err = db.QueryRow(ctx, "SELECT count(*), coalesce(sum(amount), 0)::text FROM orders").Scan(&orders, &amount)
	if err != nil {
		return err
	}
	last, err := readPosition(ctx, db)
	if err != nil {
		return err
	}
	end, err := readTopicEnd(ctx, kadm.NewClient(kafka))
	if err != nil {
		return err
	}
	fmt.Printf("postgres  %d orders, %s in all\n", orders, amount)
	fmt.Printf("kafka     %d events, worker %d behind\n", end, end-last-1)
	return nil
}

// readTopicEnd reads the offset the next event of the topic gets.
func readTopicEnd(ctx context.Context, admin *kadm.Client) (int64, error) {
	ends, err := admin.ListEndOffsets(ctx, topic)
	if err != nil {
		return 0, err
	}
	end, ok := ends.Lookup(topic, partition)
	if !ok || end.Err != nil {
		return 0, fmt.Errorf("end of %s: %v", topic, end.Err)
	}
	return end.Offset, nil
}

// placeOrder writes the row, then publishes the event; no outbox, so a failed publish leaves the row alone.
func placeOrder(ctx context.Context, db *pgxpool.Pool, kafka *kgo.Client, o order, createdAt time.Time) (int64, error) {
	var id int64
	err := db.QueryRow(ctx, "INSERT INTO orders (customer_id, amount, currency, created_at) VALUES ($1, $2, $3, $4) RETURNING id",
		o.CustomerID, o.Amount, o.Currency, createdAt).Scan(&id)
	if err != nil {
		return 0, err
	}
	value, err := json.Marshal(event{
		V:          eventVersion,
		OrderID:    id,
		CustomerID: o.CustomerID,
		Amount:     o.Amount,
		Currency:   o.Currency,
	})
	if err != nil {
		return 0, err
	}
	if err := kafka.ProduceSync(ctx, &kgo.Record{Topic: topic, Value: value}).FirstErr(); err != nil {
		return 0, fmt.Errorf("order %d: publish: %w", id, err)
	}
	return id, nil
}

func addToTotal(ctx context.Context, tx pgx.Tx, e event) error {
	_, err := tx.Exec(ctx, `INSERT INTO customer_totals (customer_id, orders, total) VALUES ($1, 1, $2)
		ON CONFLICT (customer_id) DO UPDATE
		SET orders = customer_totals.orders + 1, total = customer_totals.total + excluded.total`,
		e.CustomerID, e.Amount)
	return err
}

func readTotal(ctx context.Context, db *pgxpool.Pool, customerID string) (map[string]any, error) {
	id, err := strconv.Atoi(customerID)
	if err != nil {
		return nil, err
	}
	var (
		orders int64
		total  string
	)
	err = db.QueryRow(ctx, "SELECT orders, total::text FROM customer_totals WHERE customer_id = $1", id).
		Scan(&orders, &total)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return map[string]any{"customer_id": id, "orders": orders, "total": total}, nil
}

func connect(ctx context.Context) (*pgxpool.Pool, *kgo.Client, error) {
	db, err := pgxpool.New(ctx, os.Getenv("PG_DSN"))
	if err != nil {
		return nil, nil, err
	}
	kafka, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(os.Getenv("KAFKA_BROKERS"), ",")...),
		kgo.WithLogger(kgo.BasicLogger(os.Stderr, kgo.LogLevelWarn, nil)),
		kgo.DefaultProduceTopic(topic),
	)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	return db, kafka, nil
}

func listen(ctx context.Context, addr string, handler http.Handler) error {
	srv := &http.Server{Addr: addr, Handler: handler}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()
	log.Printf("listening on %s", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
