package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func openTestStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(context.Background(), path, Options{BusyTimeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s
}

func TestOpenCreatesWALAndPragmas(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub dir", "bot.db")
	s := openTestStore(t, path)
	ctx := context.Background()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("arquivo do banco não existe: %v", err)
	}

	var journal string
	if err := s.DB().QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if !strings.EqualFold(journal, "wal") {
		t.Fatalf("journal_mode = %q, quer wal", journal)
	}

	var busy int64
	if err := s.DB().QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatalf("busy_timeout: %v", err)
	}
	if busy != 5000 {
		t.Fatalf("busy_timeout = %d, quer 5000", busy)
	}

	var fk int
	if err := s.DB().QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("foreign_keys = %d, quer 1", fk)
	}

	if err := s.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestMigrateAndMetaRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bot.db")
	ctx := context.Background()

	s := openTestStore(t, path)
	n, err := s.Migrate(ctx)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if n != 8 {
		t.Fatalf("primeira migração aplicou %d, quer 8", n)
	}

	n, err = s.Migrate(ctx)
	if err != nil {
		t.Fatalf("segunda Migrate: %v", err)
	}
	if n != 0 {
		t.Fatalf("segunda migração aplicou %d, quer 0", n)
	}

	if _, err := s.GetMeta(ctx, "inexistente"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetMeta ausente = %v, quer ErrNotFound", err)
	}
	if err := s.SetMeta(ctx, "chave", "valor"); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	got, err := s.GetMeta(ctx, "chave")
	if err != nil {
		t.Fatalf("GetMeta: %v", err)
	}
	if got != "valor" {
		t.Fatalf("GetMeta = %q, quer valor", got)
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Reabrir deve manter os dados e não reaplicar migrações.
	s2 := openTestStore(t, path)
	n, err = s2.Migrate(ctx)
	if err != nil {
		t.Fatalf("Migrate após reabrir: %v", err)
	}
	if n != 0 {
		t.Fatalf("Migrate após reabrir aplicou %d, quer 0", n)
	}
	got, err = s2.GetMeta(ctx, "chave")
	if err != nil {
		t.Fatalf("GetMeta após reabrir: %v", err)
	}
	if got != "valor" {
		t.Fatalf("GetMeta após reabrir = %q", got)
	}
}

func TestDistanceQuoteMigrationPreservesExistingOrders(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "bot.db"))
	migrations, err := fs.Sub(embeddedMigrations, "migrations")
	if err != nil {
		t.Fatalf("fs.Sub: %v", err)
	}
	entries, err := fs.ReadDir(migrations, ".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	oldMigrations := fstest.MapFS{}
	for _, entry := range entries {
		if entry.Name() >= "0008_distance_delivery_quote.sql" {
			continue
		}
		data, err := fs.ReadFile(migrations, entry.Name())
		if err != nil {
			t.Fatalf("ReadFile %s: %v", entry.Name(), err)
		}
		oldMigrations[entry.Name()] = &fstest.MapFile{Data: data}
	}
	if _, err := applyMigrations(ctx, s.db, oldMigrations); err != nil {
		t.Fatalf("apply migrations 0001-0007: %v", err)
	}

	const timestamp = "2026-12-05T19:00:00Z"
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO customers (wa_jid, phone, created_at, last_seen_at) VALUES ('customer@s.whatsapp.net', '5511999999999', ?, ?)`,
		timestamp, timestamp); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO delivery_areas (name, fee_cents, created_at, updated_at) VALUES ('Centro', 500, ?, ?)`,
		timestamp, timestamp); err != nil {
		t.Fatalf("insert area: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO carts (customer_id, status, area_id, address_json, version, created_at, updated_at)
		VALUES (1, 'converted', 1, '{}', 2, ?, ?)`, timestamp, timestamp); err != nil {
		t.Fatalf("insert cart: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO checkout_sessions (token_hash, customer_id, cart_id, cart_version, area_id,
			address_json, subtotal_cents, delivery_fee_cents, total_cents, expires_at, created_at)
		VALUES ('hash', 1, 1, 2, 1, '{}', 1000, 500, 1500, ?, ?)`, timestamp, timestamp); err != nil {
		t.Fatalf("insert checkout: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO orders (code, checkout_id, customer_id, status, subtotal_cents, delivery_fee_cents,
			total_cents, area_id, address_json, created_at, updated_at)
		VALUES ('ORD-OLD', 1, 1, 'awaiting_payment', 1000, 500, 1500, 1, '{}', ?, ?)`,
		timestamp, timestamp); err != nil {
		t.Fatalf("insert order: %v", err)
	}

	migration, err := fs.ReadFile(embeddedMigrations, "migrations/0008_distance_delivery_quote.sql")
	if err != nil {
		t.Fatalf("read distance quote migration: %v", err)
	}
	if _, err := applyMigrations(ctx, s.db, fstest.MapFS{
		"0008_distance_delivery_quote.sql": &fstest.MapFile{Data: migration},
	}); err != nil {
		t.Fatalf("apply distance quote migration with existing order: %v", err)
	}

	var checkouts, orders int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM checkout_sessions`).Scan(&checkouts); err != nil {
		t.Fatalf("count checkouts: %v", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE code = 'ORD-OLD'`).Scan(&orders); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	if checkouts != 1 || orders != 1 {
		t.Fatalf("migration lost existing data: checkouts=%d orders=%d", checkouts, orders)
	}
	rows, err := s.db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign key violations after migration")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate foreign_key_check: %v", err)
	}
}

func TestChecksumMismatchBlocksStartup(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "bot.db"))
	ctx := context.Background()
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`UPDATE schema_migrations SET checksum = 'adulterado' WHERE version = '0001_init'`,
	); err != nil {
		t.Fatalf("adulterar checksum: %v", err)
	}
	if _, err := s.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "alterada") {
		t.Fatalf("Migrate com checksum adulterado = %v, quer erro de alteração", err)
	}
}

func TestWithTxCommitAndRollback(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "bot.db"))
	ctx := context.Background()
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	if err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error { return nil }); err != nil {
		t.Fatalf("WithTx vazia: %v", err)
	}

	err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO app_meta (key, value, updated_at) VALUES (?, ?, ?)`,
			"rollback", "x", time.Now().UTC().Format(time.RFC3339Nano),
		); err != nil {
			return err
		}
		return errors.New("falha proposital")
	})
	if err == nil || err.Error() != "falha proposital" {
		t.Fatalf("WithTx = %v, quer erro proposital", err)
	}
	if _, err := s.GetMeta(ctx, "rollback"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rollback não desfez inserção: %v", err)
	}

	if err := s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO app_meta (key, value, updated_at) VALUES (?, ?, ?)`,
			"commit", "ok", time.Now().UTC().Format(time.RFC3339Nano),
		)
		return err
	}); err != nil {
		t.Fatalf("WithTx commit: %v", err)
	}
	if got, err := s.GetMeta(ctx, "commit"); err != nil || got != "ok" {
		t.Fatalf("GetMeta pós-commit = %q, %v", got, err)
	}
}

func TestConcurrentMetaWrites(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "bot.db"))
	ctx := context.Background()
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	const writers = 100
	errCh := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("chave-%03d", i)
			if err := s.SetMeta(ctx, key, "valor"); err != nil {
				errCh <- err
				return
			}
			if _, err := s.GetMeta(ctx, key); err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("operação concorrente: %v", err)
	}

	var count int
	if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM app_meta`).Scan(&count); err != nil {
		t.Fatalf("contar metadados: %v", err)
	}
	if count != writers {
		t.Fatalf("COUNT(*) = %d, quer %d", count, writers)
	}
}

func TestInMemory(t *testing.T) {
	s := openTestStore(t, ":memory:")
	ctx := context.Background()
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if err := s.SetMeta(ctx, "k", "v"); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	if got, err := s.GetMeta(ctx, "k"); err != nil || got != "v" {
		t.Fatalf("GetMeta = %q, %v", got, err)
	}
}

func TestApplyMigrationsRollbackOnFailure(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "bot.db"))
	ctx := context.Background()

	fsys := fstest.MapFS{
		"0001_ok.sql": &fstest.MapFile{
			Data: []byte(`CREATE TABLE t1 (id INTEGER PRIMARY KEY) STRICT;`),
		},
		"0002_bad.sql": &fstest.MapFile{
			Data: []byte(`CREATE TABLE t2 (`),
		},
	}
	n, err := applyMigrations(ctx, s.DB(), fsys)
	if err == nil {
		t.Fatal("esperava erro na migração inválida")
	}
	if n != 1 {
		t.Fatalf("aplicadas antes do erro = %d, quer 1", n)
	}
	if !strings.Contains(err.Error(), "0002_bad") {
		t.Fatalf("erro = %v, deve citar a migração 0002_bad", err)
	}

	var t1 int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 't1'`,
	).Scan(&t1); err != nil {
		t.Fatal(err)
	}
	if t1 != 1 {
		t.Fatal("tabela t1 não foi criada")
	}

	var t2 int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 't2'`,
	).Scan(&t2); err != nil {
		t.Fatal(err)
	}
	if t2 != 0 {
		t.Fatal("tabela t2 foi criada apesar do erro")
	}

	var applied int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM schema_migrations WHERE version LIKE '0002%'`,
	).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 0 {
		t.Fatal("migração inválida foi registrada")
	}
}

func TestLoadMigrationsValidation(t *testing.T) {
	if _, err := loadMigrations(fstest.MapFS{
		"README.md": &fstest.MapFile{Data: []byte("x")},
	}); err == nil {
		t.Fatal("esperava erro para nome inválido")
	}

	if _, err := loadMigrations(fstest.MapFS{}); err == nil {
		t.Fatal("esperava erro para conjunto vazio")
	}

	if _, err := loadMigrations(fstest.MapFS{
		"0001_vazia.sql": &fstest.MapFile{Data: []byte("   \n")},
	}); err == nil {
		t.Fatal("esperava erro para migração vazia")
	}
}

func TestOpenValidation(t *testing.T) {
	if _, err := Open(context.Background(), "  ", Options{}); err == nil {
		t.Fatal("esperava erro para caminho vazio")
	}
	if _, err := Open(context.Background(), filepath.Join(t.TempDir(), "x.db"), Options{
		BusyTimeout: 10 * time.Millisecond,
	}); err == nil {
		t.Fatal("esperava erro para busy_timeout curto")
	}
}

func TestBuildDSN(t *testing.T) {
	dsn, err := buildDSN(":memory:", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn, "_txlock=immediate") {
		t.Fatalf("DSN em memória sem _txlock: %s", dsn)
	}
	if strings.Contains(dsn, "journal_mode") {
		t.Fatalf("DSN em memória não deve forçar WAL: %s", dsn)
	}

	dsn, err = buildDSN(filepath.Join(t.TempDir(), "a b", "x.db"), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(dsn, "file:///") {
		t.Fatalf("DSN deve ser URI absoluta file:///: %s", dsn)
	}
	if strings.Contains(dsn, "file://C:") {
		t.Fatalf("DSN com host inválido no Windows: %s", dsn)
	}
	if !strings.Contains(dsn, "a%20b") {
		t.Fatalf("DSN não codificou espaço: %s", dsn)
	}
	if !strings.Contains(dsn, "_txlock=immediate") {
		t.Fatalf("DSN sem _txlock: %s", dsn)
	}
}
