package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var embeddedMigrations embed.FS

var migrationNameRE = regexp.MustCompile(`^[0-9]{4}_[a-z0-9_]+\.sql$`)

const createMigrationsTable = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version    TEXT PRIMARY KEY,
	checksum   TEXT NOT NULL,
	applied_at TEXT NOT NULL
) STRICT;`

type migration struct {
	version        string
	checksum       string
	script         string
	foreignKeysOff bool
}

const disableForeignKeysDirective = "-- migrate: disable-foreign-keys"

// Migrate aplica as migrações embutidas e devolve quantas foram aplicadas
// nesta execução. Migrações já aplicadas têm o checksum conferido; editar uma
// migração antiga é erro e impede a inicialização.
func (s *Store) Migrate(ctx context.Context) (int, error) {
	root, err := fs.Sub(embeddedMigrations, "migrations")
	if err != nil {
		return 0, fmt.Errorf("store: submeter migrações embutidas: %w", err)
	}
	return applyMigrations(ctx, s.db, root)
}

func applyMigrations(ctx context.Context, db *sql.DB, fsys fs.FS) (int, error) {
	if _, err := db.ExecContext(ctx, createMigrationsTable); err != nil {
		return 0, fmt.Errorf("store: criar schema_migrations: %w", err)
	}

	migrations, err := loadMigrations(fsys)
	if err != nil {
		return 0, err
	}

	applied, err := appliedMigrations(ctx, db)
	if err != nil {
		return 0, err
	}

	count := 0
	for _, m := range migrations {
		if sum, ok := applied[m.version]; ok {
			if sum != m.checksum {
				return count, fmt.Errorf(
					"store: migração %q já aplicada foi alterada (checksum diverge); não edite migrações antigas",
					m.version,
				)
			}
			continue
		}
		if err := applyOne(ctx, db, m); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func loadMigrations(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("store: listar migrações: %w", err)
	}

	seen := make(map[string]string)
	var migrations []migration
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !migrationNameRE.MatchString(name) {
			return nil, fmt.Errorf("store: nome de migração inválido: %q (esperado NNNN_nome.sql)", name)
		}
		version := strings.TrimSuffix(name, ".sql")
		if previous, ok := seen[version]; ok {
			return nil, fmt.Errorf("store: versão de migração duplicada %q (%s e %s)", version, previous, name)
		}
		seen[version] = name

		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("store: ler migração %q: %w", name, err)
		}
		if strings.TrimSpace(string(data)) == "" {
			return nil, fmt.Errorf("store: migração %q está vazia", name)
		}
		sum := sha256.Sum256(data)
		migrations = append(migrations, migration{
			version:        version,
			checksum:       hex.EncodeToString(sum[:]),
			script:         string(data),
			foreignKeysOff: strings.Contains(string(data), disableForeignKeysDirective),
		})
	}
	if len(migrations) == 0 {
		return nil, errors.New("store: nenhuma migração encontrada")
	}
	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].version < migrations[j].version
	})
	return migrations, nil
}

func appliedMigrations(ctx context.Context, db *sql.DB) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("store: listar migrações aplicadas: %w", err)
	}
	applied := make(map[string]string)
	for rows.Next() {
		var version, checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: ler migração aplicada: %w", err)
		}
		applied[version] = checksum
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("store: iterar migrações aplicadas: %w", err)
	}
	// Fechar explicitamente antes de iniciar transações: o pool tem uma única
	// conexão e uma linha aberta bloquearia o BEGIN.
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("store: fechar consulta de migrações: %w", err)
	}
	return applied, nil
}

func applyOne(ctx context.Context, db *sql.DB, m migration) error {
	if m.foreignKeysOff {
		if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
			return fmt.Errorf("store: desabilitar foreign keys para migração %q: %w", m.version, err)
		}
		err := applyOneTransaction(ctx, db, m)
		if _, restoreErr := db.ExecContext(ctx, `PRAGMA foreign_keys = ON`); restoreErr != nil {
			return fmt.Errorf("store: reabilitar foreign keys após migração %q: %w", m.version, restoreErr)
		}
		return err
	}
	return applyOneTransaction(ctx, db, m)
}

func applyOneTransaction(ctx context.Context, db *sql.DB, m migration) error {
	tx, err := db.BeginTx(ctx, nil) // _txlock=immediate
	if err != nil {
		return fmt.Errorf("store: iniciar migração %q: %w", m.version, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if _, err := tx.ExecContext(ctx, m.script); err != nil {
		return fmt.Errorf("store: executar migração %q: %w", m.version, err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, checksum, applied_at) VALUES (?, ?, ?)`,
		m.version, m.checksum, time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		return fmt.Errorf("store: registrar migração %q: %w", m.version, err)
	}
	if m.foreignKeysOff {
		rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
		if err != nil {
			return fmt.Errorf("store: verificar foreign keys na migração %q: %w", m.version, err)
		}
		hasViolation := rows.Next()
		rowsErr := rows.Err()
		closeErr := rows.Close()
		if rowsErr != nil {
			return fmt.Errorf("store: iterar foreign_key_check na migração %q: %w", m.version, rowsErr)
		}
		if closeErr != nil {
			return fmt.Errorf("store: fechar foreign_key_check na migração %q: %w", m.version, closeErr)
		}
		if hasViolation {
			return fmt.Errorf("store: migração %q criaria violações de foreign key", m.version)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit da migração %q: %w", m.version, err)
	}
	committed = true
	return nil
}
