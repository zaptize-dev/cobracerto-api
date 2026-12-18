// Package migrations contém o schema versionado do banco SQLite do CobraCerto.
// As migrations são aplicadas de forma idempotente pelo pacote internal/db.
package migrations

// Schema é a lista versionada de migrations SQL, aplicadas em ordem.
// Cada entrada é aplicada uma única vez (registrada em schema_migrations).
var Schema = []string{
	// 001 — usuários da aplicação (autenticação JWT).
	`CREATE TABLE IF NOT EXISTS users (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		name       TEXT NOT NULL,
		email      TEXT NOT NULL UNIQUE,
		password   TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (datetime('now'))
	);`,

	// 002 — clientes (devedores) de cada usuário.
	`CREATE TABLE IF NOT EXISTS clients (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		phone      TEXT NOT NULL DEFAULT '',
		email      TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT (datetime('now')),
		updated_at TEXT NOT NULL DEFAULT (datetime('now'))
	);`,

	// 003 — cobranças Pix por cliente.
	`CREATE TABLE IF NOT EXISTS charges (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		client_id    INTEGER NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
		description  TEXT NOT NULL,
		amount_cents  INTEGER NOT NULL CHECK (amount_cents > 0),
		due_date     TEXT NOT NULL,
		status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','paid','cancelled')),
		pix_payload  TEXT NOT NULL,
		paid_at      TEXT,
		created_at   TEXT NOT NULL DEFAULT (datetime('now')),
		updated_at   TEXT NOT NULL DEFAULT (datetime('now'))
	);`,

	// 004 — índice de listagem por status/vencimento (painel de atraso).
	`CREATE INDEX IF NOT EXISTS idx_charges_user_status_due ON charges(user_id, status, due_date);`,

	// 005 — índice de clientes por usuário.
	`CREATE INDEX IF NOT EXISTS idx_clients_user ON clients(user_id);`,
}
