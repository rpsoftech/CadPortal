package chatbot

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // the pgx5:// driver
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/rpsoftech/cad-portal/backend/chatbot/migrations"
)

// MigrationsTable is the module's own version table, apart from the host's.
const MigrationsTable = "chatbot_schema_migrations"

// Migrate applies the module's pending migrations to the database at dbURL (postgres:// or pgx5://).
// Call it once at start, after the host's own migrations; it touches only the module's tables.
func Migrate(dbURL string) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, migrateURL(dbURL))
	if err != nil {
		return fmt.Errorf("chatbot migrate init: %w", err)
	}
	defer m.Close()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("chatbot migrate up: %w", err)
	}
	return nil
}

func migrateURL(dbURL string) string {
	for _, p := range []string{"postgresql://", "postgres://"} {
		if strings.HasPrefix(dbURL, p) {
			dbURL = "pgx5://" + dbURL[len(p):]
		}
	}
	u, err := url.Parse(dbURL)
	if err != nil {
		return dbURL
	}
	q := u.Query()
	q.Set("x-migrations-table", MigrationsTable)
	u.RawQuery = q.Encode()
	return u.String()
}
