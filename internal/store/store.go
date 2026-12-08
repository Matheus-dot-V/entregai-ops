// Package store abre e mantém o banco SQLite do bot.
//
// Garantias:
//   - um único processo/instância por banco (o bot é single-instance);
//   - WAL, foreign_keys=ON, synchronous=NORMAL e busy_timeout configurável;
//   - uma única conexão lógica, serializando leituras e escritas;
//   - toda transação usa BEGIN IMMEDIATE (_txlock=immediate), evitando a
//     promoção tardia de lock e reduzindo SQLITE_BUSY em escritas;
//   - SQL de aplicação sempre parametrizado.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver SQLite puro em Go (sem CGO)

	"deliverybot/internal/domain"
)

const (
	defaultBusyTimeout = 5 * time.Second
	minBusyTimeout     = 100 * time.Millisecond
	maxBusyTimeout     = 60 * time.Second
)

// ErrNotFound indica que um registro não existe.
var ErrNotFound = domain.ErrNotFound

// Options controla a abertura do banco.
type Options struct {
	BusyTimeout time.Duration
}

// Store encapsula o pool SQLite.
type Store struct {
	db     *sql.DB
	path   string
	memory bool
}

// Open cria o diretório se necessário, abre o SQLite com as pragmas exigidas e
// valida a configuração efetiva da conexão.
func Open(ctx context.Context, path string, opts Options) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("store: caminho do banco vazio")
	}

	busy := opts.BusyTimeout
	if busy == 0 {
		busy = defaultBusyTimeout
	}
	if busy < minBusyTimeout || busy > maxBusyTimeout {
		return nil, fmt.Errorf("store: busy_timeout fora da faixa %s-%s", minBusyTimeout, maxBusyTimeout)
	}

	memory := path == ":memory:"
	if !memory {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("store: resolver caminho %q: %w", path, err)
		}
		path = abs
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return nil, fmt.Errorf("store: criar diretório do banco: %w", err)
		}
	}

	dsn, err := buildDSN(path, busy)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: abrir sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: conectar em %q: %w", path, err)
	}

	s := &Store{db: db, path: path, memory: memory}
	if err := s.verifyPragmas(ctx, busy); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func buildDSN(path string, busy time.Duration) (string, error) {
	busyMS := int(busy / time.Millisecond)
	if busyMS < 1 {
		busyMS = 1
	}

	q := url.Values{}
	q.Add("_pragma", "busy_timeout("+fmt.Sprint(busyMS)+")")
	q.Add("_pragma", "foreign_keys(ON)")
	if path != ":memory:" {
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "synchronous(NORMAL)")
	}
	q.Set("_txlock", "immediate")

	if path == ":memory:" {
		return "file::memory:?" + q.Encode(), nil
	}

	// SQLite no Windows exige file:///C:/... (três barras). Em Unix o caminho
	// absoluto já começa com "/" e o resultado também é file:///....
	slashPath := filepath.ToSlash(path)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	u := url.URL{Scheme: "file", Path: slashPath}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (s *Store) verifyPragmas(ctx context.Context, busy time.Duration) error {
	var journal string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err != nil {
		return fmt.Errorf("store: ler journal_mode: %w", err)
	}
	if !s.memory && !strings.EqualFold(journal, "wal") {
		return fmt.Errorf("store: journal_mode efetivo = %q, esperado wal", journal)
	}

	var busyMS int64
	if err := s.db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyMS); err != nil {
		return fmt.Errorf("store: ler busy_timeout: %w", err)
	}
	wantMS := int64(busy / time.Millisecond)
	if busyMS != wantMS {
		return fmt.Errorf("store: busy_timeout efetivo = %dms, esperado %dms", busyMS, wantMS)
	}

	var foreignKeys int
	if err := s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return fmt.Errorf("store: ler foreign_keys: %w", err)
	}
	if foreignKeys != 1 {
		return errors.New("store: foreign_keys não está ativo")
	}

	if !s.memory {
		var synchronous int
		if err := s.db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
			return fmt.Errorf("store: ler synchronous: %w", err)
		}
		if synchronous != 1 { // 1 = NORMAL
			return fmt.Errorf("store: synchronous efetivo = %d, esperado 1 (NORMAL)", synchronous)
		}
	}
	return nil
}

// DB expõe o pool para os demais pacotes internos. O chamador não deve abrir
// conexões extras nem executar DDL fora das migrações.
func (s *Store) DB() *sql.DB { return s.db }

// Path devolve o caminho efetivo (absoluto, exceto ":memory:").
func (s *Store) Path() string { return s.path }

// Close fecha o banco.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Ping verifica a conectividade para health checks.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// WithTx executa fn em uma transação. Como a conexão usa _txlock=immediate,
// a transação adquire o lock de escrita já no BEGIN. Rollback é automático em
// erro ou panic; commit só ocorre se fn retornar nil.
func (s *Store) WithTx(ctx context.Context, fn func(context.Context, *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: iniciar transação: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	committed = true
	return nil
}

// SetMeta grava ou atualiza um valor de metadados internos.
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	if key == "" {
		return errors.New("store: chave de metadados vazia")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO app_meta (key, value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			value = excluded.value,
			updated_at = excluded.updated_at`,
		key, value, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: gravar metadado %q: %w", key, err)
	}
	return nil
}

// GetMeta lê um valor de metadados internos. Retorna ErrNotFound se ausente.
func (s *Store) GetMeta(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: ler metadado %q: %w", key, err)
	}
	return value, nil
}
