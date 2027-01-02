// Package migrations holds the chat bot module's own SQL migrations.
package migrations

import "embed"

// FS is the module's migrations, applied with their own version table (chatbot_schema_migrations), so
// they never mix with the host's.
//
//go:embed *.sql
var FS embed.FS
