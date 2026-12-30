package production

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open(ctx context.Context, dsn string) (*gorm.DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: dsn, PreferSimpleProtocol: true,
	}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true})
	if err != nil {
		return nil, errors.New("open PostgreSQL failed")
	}
	pool, err := db.DB()
	if err != nil {
		return nil, errors.New("get PostgreSQL pool failed")
	}
	pool.SetMaxOpenConns(4)
	pool.SetMaxIdleConns(2)
	pool.SetConnMaxLifetime(5 * time.Minute)
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, errors.New("connect PostgreSQL failed")
	}
	return db, nil
}

type migration struct {
	name   string
	number int
	body   string
	sum    string
}

var migrationName = regexp.MustCompile(`^([0-9]{6})_[A-Za-z0-9_-]+\.sql$`)
var dollarTag = regexp.MustCompile(`^(\$\$|\$[A-Za-z_][A-Za-z0-9_]*\$)`)

// Migrate applies transactional, immutable, numbered SQL files. The lock is
// held on one PostgreSQL connection, not merely on a pool.
func Migrate(ctx context.Context, db *gorm.DB, directory string) error {
	files, err := readMigrations(directory)
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		if err := conn.Exec("SELECT pg_advisory_lock(581304129, 13)").Error; err != nil {
			return errors.New("acquire migration lock failed")
		}
		defer conn.WithContext(context.Background()).Exec("SELECT pg_advisory_unlock(581304129, 13)")
		var tableExists bool
		if err := conn.Raw(`SELECT EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'schema_migrations'
		)`).Scan(&tableExists).Error; err != nil {
			return err
		}
		if !tableExists {
			var assetsExist bool
			if err := conn.Raw(`SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = current_schema() AND table_name IN ('users', 'assets')
			)`).Scan(&assetsExist).Error; err != nil {
				return err
			}
			if assetsExist {
				return errors.New("existing business tables without migration ledger; refusing to replay SQL")
			}
			// Match the existing main-branch ledger so cmd/server and Batch 13
			// share one schema_migrations table: version=filename, checksum, executed_at.
			if err := conn.Exec(`CREATE TABLE schema_migrations (
				version VARCHAR(255) PRIMARY KEY,
				checksum VARCHAR(64) NOT NULL,
				executed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			)`).Error; err != nil {
				return err
			}
		}
		if err := conn.Exec("ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS batch13_sha256 TEXT").Error; err != nil {
			return err
		}
		var cols []struct {
			ColumnName string
			DataType   string
		}
		if err := conn.Raw(`SELECT column_name, data_type
			FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'schema_migrations'`).Scan(&cols).Error; err != nil {
			return err
		}
		fields := map[string]string{}
		for _, col := range cols {
			fields[col.ColumnName] = col.DataType
		}
		if _, ok := fields["dirty"]; ok {
			return errors.New("unsupported dirty-version migration ledger; reconcile before deploying")
		}
		key := "version"
		if _, ok := fields[key]; !ok {
			key = "filename"
		}
		kind, ok := fields[key]
		if !ok {
			return errors.New("schema_migrations must contain version or filename")
		}
		numeric := kind == "integer" || kind == "bigint" || kind == "smallint"
		if !numeric && kind != "text" && kind != "character varying" && kind != "character" {
			return errors.New("unsupported migration key type")
		}
		sumExpr := "COALESCE(batch13_sha256, '')"
		if _, ok := fields["checksum"]; ok {
			sumExpr = "COALESCE(NULLIF(checksum, ''), batch13_sha256, '')"
		}
		var rows []struct {
			Key string
			Sum string
		}
		if err := conn.Raw("SELECT " + key + "::text AS key, " + sumExpr + " AS sum FROM schema_migrations").Scan(&rows).Error; err != nil {
			return err
		}
		applied := map[int]string{}
		maxApplied := 0
		style := "filename"
		if numeric {
			style = "number"
		}
		seenStyle := ""
		for _, row := range rows {
			found := false
			for _, f := range files {
				var rowStyle string
				switch row.Key {
				case f.name:
					rowStyle = "filename"
				case strings.TrimSuffix(f.name, ".sql"):
					rowStyle = "stem"
				case strconv.Itoa(f.number):
					rowStyle = "number"
				case fmt.Sprintf("%06d", f.number):
					rowStyle = "padded"
				default:
					continue
				}
				if seenStyle != "" && seenStyle != rowStyle {
					return errors.New("mixed migration ledger key styles")
				}
				seenStyle, style = rowStyle, rowStyle
				if _, duplicate := applied[f.number]; duplicate {
					return errors.New("duplicate migration ledger version")
				}
				if row.Sum != "" && row.Sum != f.sum {
					return fmt.Errorf("migration %s was modified after execution", f.name)
				}
				applied[f.number] = row.Key
				if f.number > maxApplied {
					maxApplied = f.number
				}
				found = true
				break
			}
			if !found {
				return fmt.Errorf("migration ledger version %q has no matching source", row.Key)
			}
		}
		for _, f := range files {
			if _, ok := applied[f.number]; ok {
				continue
			}
			if f.number <= maxApplied {
				return fmt.Errorf("missing earlier migration %s; refusing out-of-order execution", f.name)
			}
			var value any = f.name
			switch style {
			case "stem":
				value = strings.TrimSuffix(f.name, ".sql")
			case "number":
				if numeric {
					value = f.number
				} else {
					value = strconv.Itoa(f.number)
				}
			case "padded":
				value = fmt.Sprintf("%06d", f.number)
			}
			body, err := transactionBody(f.body)
			if err != nil {
				return fmt.Errorf("%s: %w", f.name, err)
			}
			err = conn.Transaction(func(tx *gorm.DB) error {
				if err := tx.Exec(body).Error; err != nil {
					return err
				}
				columns := []string{key, "batch13_sha256"}
				args := []any{value, f.sum}
				if _, ok := fields["checksum"]; ok {
					columns = append(columns, "checksum")
					args = append(args, f.sum)
				}
				if _, ok := fields["executed_at"]; ok {
					columns = append(columns, "executed_at")
					args = append(args, time.Now().UTC())
				}
				placeholders := strings.Repeat("?, ", len(columns))
				placeholders = strings.TrimSuffix(placeholders, ", ")
				return tx.Exec("INSERT INTO schema_migrations ("+strings.Join(columns, ", ")+") VALUES ("+placeholders+")", args...).Error
			})
			if err != nil {
				return fmt.Errorf("migration %s failed: %w", f.name, err)
			}
		}
		return nil
	})
}

func readMigrations(directory string) ([]migration, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	out := make([]migration, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := migrationName.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("invalid migration filename %q", entry.Name())
		}
		n, _ := strconv.Atoi(match[1])
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(data)
		out = append(out, migration{entry.Name(), n, string(data), hex.EncodeToString(digest[:])})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].number < out[j].number })
	if len(out) < 10 {
		return nil, errors.New("Batch 13 requires migrations 000001 through 000010")
	}
	for i, file := range out {
		if file.number != i+1 {
			return nil, fmt.Errorf("migration numbering gap or duplicate at %s", file.name)
		}
	}
	return out, nil
}

type sqlStatement struct {
	start int
	end   int
	words []string
}

func isWord(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' ||
		c >= '0' && c <= '9' || c == '_'
}

// Track top-level statement boundaries without mistaking quoted strings,
// comments or dollar-quoted PL/pgSQL bodies for transaction commands.
func scanStatements(sql string) ([]sqlStatement, error) {
	var out []sqlStatement
	stmt := sqlStatement{start: -1}
	add := func(end int) {
		if stmt.start >= 0 {
			stmt.end = end
			out = append(out, stmt)
		}
		stmt = sqlStatement{start: -1}
	}
	for i := 0; i < len(sql); {
		c := sql[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if strings.HasPrefix(sql[i:], "--") {
			n := strings.IndexByte(sql[i:], '\n')
			if n < 0 {
				break
			}
			i += n + 1
			continue
		}
		if strings.HasPrefix(sql[i:], "/*") {
			depth := 1
			i += 2
			for i < len(sql) && depth > 0 {
				switch {
				case strings.HasPrefix(sql[i:], "/*"):
					depth++
					i += 2
				case strings.HasPrefix(sql[i:], "*/"):
					depth--
					i += 2
				default:
					i++
				}
			}
			if depth != 0 {
				return nil, errors.New("unterminated SQL comment")
			}
			continue
		}
		if c == ';' {
			i++
			add(i)
			continue
		}
		if stmt.start == -1 {
			stmt.start = i
		}
		switch {
		case c == '\'' || c == '"':
			escape := c == '\'' && i > 0 && (sql[i-1] == 'e' || sql[i-1] == 'E') &&
				(i == 1 || !isWord(sql[i-2]))
			i++
			closed := false
			for i < len(sql) {
				if escape && sql[i] == '\\' {
					i += 2
					continue
				}
				if sql[i] == c {
					i++
					if i < len(sql) && sql[i] == c {
						i++
						continue
					}
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, errors.New("unterminated SQL string")
			}
		case c == '$':
			tag := dollarTag.FindString(sql[i:])
			if tag == "" {
				i++
				continue
			}
			i += len(tag)
			n := strings.Index(sql[i:], tag)
			if n < 0 {
				return nil, errors.New("unterminated dollar quoted string")
			}
			i += n + len(tag)
		case isWord(c):
			start := i
			for i < len(sql) && isWord(sql[i]) {
				i++
			}
			if len(stmt.words) < 3 {
				stmt.words = append(stmt.words, strings.ToUpper(sql[start:i]))
			}
		default:
			i++
		}
	}
	add(len(sql))
	return out, nil
}

func firstWord(s sqlStatement) string {
	if len(s.words) == 0 {
		return ""
	}
	return s.words[0]
}

func isBegin(s sqlStatement) bool {
	return firstWord(s) == "BEGIN" ||
		len(s.words) > 1 && s.words[0] == "START" && s.words[1] == "TRANSACTION"
}

func isCommit(s sqlStatement) bool {
	return firstWord(s) == "COMMIT" || firstWord(s) == "END"
}

func transactionBody(body string) (string, error) {
	body = strings.TrimPrefix(body, "\uFEFF")
	stmts, err := scanStatements(body)
	if err != nil {
		return "", err
	}
	if len(stmts) == 0 {
		return "", errors.New("empty migration")
	}
	begin, commit := isBegin(stmts[0]), isCommit(stmts[len(stmts)-1])
	if begin || commit {
		if !begin || !commit || len(stmts) < 3 ||
			len(stmts[0].words) != 1 || len(stmts[len(stmts)-1].words) != 1 {
			return "", errors.New("only plain outer BEGIN; COMMIT; wrappers are supported")
		}
		body = body[stmts[0].end:stmts[len(stmts)-1].start]
		stmts = stmts[1 : len(stmts)-1]
	}
	for _, stmt := range stmts {
		switch firstWord(stmt) {
		case "BEGIN", "START", "COMMIT", "END", "ROLLBACK", "SAVEPOINT", "RELEASE", "ABORT":
			return "", errors.New("nested transaction control is not allowed in migrations")
		case "PREPARE", "SET":
			if len(stmt.words) > 1 && stmt.words[1] == "TRANSACTION" {
				return "", errors.New("transaction control is not allowed in migrations")
			}
		}
	}
	return body, nil
}

// DSNFromEnvironment supports either the configured URL or the conventional
// DB_* environment settings. A remote connection defaults to TLS.
func DSNFromEnvironment() string {
	if s := strings.TrimSpace(os.Getenv("DATABASE_URL")); s != "" {
		return s
	}
	host := firstEnv("DB_HOST", "DATABASE_HOST")
	user := firstEnv("DB_USER", "DB_USERNAME", "DATABASE_USER", "DATABASE_USERNAME")
	name := firstEnv("DB_NAME", "DATABASE_NAME")
	if host == "" || user == "" || name == "" {
		return ""
	}
	port := firstEnv("DB_PORT", "DATABASE_PORT")
	if port == "" {
		port = "5432"
	}
	mode := firstEnv("DB_SSLMODE", "DATABASE_SSLMODE")
	if mode == "" {
		mode = "verify-full"
	}
	dsn := url.URL{Scheme: "postgres", Host: net.JoinHostPort(host, port), Path: "/" + name,
		User: url.UserPassword(user, firstEnv("DB_PASSWORD", "DATABASE_PASSWORD"))}
	q := dsn.Query()
	q.Set("sslmode", mode)
	dsn.RawQuery = q.Encode()
	return dsn.String()
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}
