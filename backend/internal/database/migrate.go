package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

const migrationTable = "schema_migrations"

func Migrate(ctx context.Context, db *gorm.DB, directory string) error {
	if db == nil {
		return fmt.Errorf("database is not initialized")
	}

	if strings.TrimSpace(directory) == "" {
		return fmt.Errorf("migration directory cannot be empty")
	}

	if err := createMigrationTable(ctx, db); err != nil {
		return err
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read migration directory: %w", err)
	}

	var files []string

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()

		if !strings.HasSuffix(strings.ToLower(name), ".sql") {
			continue
		}

		files = append(files, filepath.Join(directory, name))
	}

	sort.Strings(files)

	for _, file := range files {
		if err := applyMigration(ctx, db, file); err != nil {
			return err
		}
	}

	return nil
}

func createMigrationTable(ctx context.Context, db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get database connection: %w", err)
	}

	query := `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version VARCHAR(255) PRIMARY KEY,
			checksum VARCHAR(64) NOT NULL,
			executed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`

	if _, err := sqlDB.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}

	return nil
}

func applyMigration(ctx context.Context, db *gorm.DB, file string) error {
	name := filepath.Base(file)

	if !validMigrationName(name) {
		return fmt.Errorf("invalid migration filename: %s", name)
	}

	content, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("read migration %s: %w", name, err)
	}

	checksum := fmt.Sprintf("%x", sha256Sum(content))

	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get database connection: %w", err)
	}

	var existingChecksum string

	err = sqlDB.QueryRowContext(
		ctx,
		"SELECT checksum FROM schema_migrations WHERE version = $1",
		name,
	).Scan(&existingChecksum)

	if err == nil {
		if existingChecksum != checksum {
			return fmt.Errorf(
				"migration %s has changed after execution; create a new migration instead",
				name,
			)
		}

		return nil
	}

	if err != sql.ErrNoRows {
		return fmt.Errorf("check migration %s: %w", name, err)
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", name, err)
	}

	committed := false

	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	statements, err := splitSQLStatements(string(content))
	if err != nil {
		return fmt.Errorf("parse migration %s: %w", name, err)
	}

	for index, statement := range statements {
		normalized := strings.ToUpper(strings.TrimSpace(statement))

		if normalized == "BEGIN" ||
			normalized == "BEGIN TRANSACTION" ||
			normalized == "COMMIT" ||
			normalized == "COMMIT TRANSACTION" {
			continue
		}

		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf(
				"execute migration %s statement %d: %w",
				name,
				index+1,
				err,
			)
		}
	}

	_, err = tx.ExecContext(
		ctx,
		"INSERT INTO schema_migrations (version, checksum, executed_at) VALUES ($1, $2, $3)",
		name,
		checksum,
		time.Now().UTC(),
	)

	if err != nil {
		return fmt.Errorf("record migration %s: %w", name, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s: %w", name, err)
	}

	committed = true

	return nil
}

func validMigrationName(name string) bool {
	if !strings.HasSuffix(name, ".sql") {
		return false
	}

	if len(name) < 11 {
		return false
	}

	for _, char := range name[:6] {
		if char < '0' || char > '9' {
			return false
		}
	}

	return true
}

func splitSQLStatements(content string) ([]string, error) {
	var statements []string
	var current strings.Builder

	var quote byte
	var dollarTag string

	for i := 0; i < len(content); i++ {
		ch := content[i]

		if dollarTag != "" {
			if strings.HasPrefix(content[i:], dollarTag) {
				current.WriteString(dollarTag)
				i += len(dollarTag) - 1
				dollarTag = ""
				continue
			}

			current.WriteByte(ch)
			continue
		}

		if quote != 0 {
			current.WriteByte(ch)

			if ch == quote {
				if i+1 < len(content) && content[i+1] == quote {
					current.WriteByte(content[i+1])
					i++
					continue
				}

				if i > 0 && content[i-1] == '\\' {
					continue
				}

				quote = 0
			}

			continue
		}

		if ch == '\'' || ch == '"' {
			quote = ch
			current.WriteByte(ch)
			continue
		}

		if ch == '$' {
			end := i + 1

			for end < len(content) &&
				(content[end] == '_' ||
					content[end] >= 'a' && content[end] <= 'z' ||
					content[end] >= 'A' && content[end] <= 'Z' ||
					content[end] >= '0' && content[end] <= '9') {
				end++
			}

			if end < len(content) && content[end] == '$' {
				dollarTag = content[i : end+1]
				current.WriteString(dollarTag)
				i = end
				continue
			}
		}

		if ch == ';' {
			statement := strings.TrimSpace(current.String())
			if statement != "" {
				statements = append(statements, statement)
			}

			current.Reset()
			continue
		}

		current.WriteByte(ch)
	}

	if quote != 0 || dollarTag != "" {
		return nil, fmt.Errorf("unterminated SQL string or dollar-quoted block")
	}

	last := strings.TrimSpace(current.String())
	if last != "" {
		statements = append(statements, last)
	}

	return statements, nil
}

func sha256Sum(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}
