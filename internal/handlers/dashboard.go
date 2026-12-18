package handlers

import (
	"database/sql"
	"net/http"
	"time"

	"cobracerto/app/internal/auth"
)

// DashboardHandler entrega os agregados do painel do usuário autenticado
// (GET /api/dashboard/summary).
type DashboardHandler struct{ DB *sql.DB }

type summaryResp struct {
	Totals struct {
		Clients    int64   `json:"clients"`
		Charges    int64   `json:"charges"`
		Pending    int64   `json:"pending"`
		Paid       int64   `json:"paid"`
		Overdue    int64   `json:"overdue"`
		AmountDue  float64 `json:"amount_due_cents"`  // centavos em aberto (pending)
		AmountPaid float64 `json:"amount_paid_cents"` // centavos recebidos (paid)
	} `json:"totals"`
	RecentCharges []dashboardCharge `json:"recent_charges"`
}

type dashboardCharge struct {
	ID          int64  `json:"id"`
	ClientName  string `json:"client_name"`
	Description string `json:"description"`
	AmountCents int64  `json:"amount_cents"`
	DueDate     string `json:"due_date"`
	Status      string `json:"status"`
	OverdueDays int    `json:"overdue_days"`
}

// Summary agrega números do painel em uma única query por métrica.
func (h *DashboardHandler) Summary(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	now := time.Now().UTC()
	var s summaryResp

	queries := []struct {
		dst  *int64
		stmt string
	}{
		{&s.Totals.Clients, `SELECT COUNT(*) FROM clients WHERE user_id = ?`},
		{&s.Totals.Charges, `SELECT COUNT(*) FROM charges WHERE user_id = ?`},
		{&s.Totals.Pending, `SELECT COUNT(*) FROM charges WHERE user_id = ? AND status = 'pending' AND due_date >= ?`},
		{&s.Totals.Paid, `SELECT COUNT(*) FROM charges WHERE user_id = ? AND status = 'paid'`},
		{&s.Totals.Overdue, `SELECT COUNT(*) FROM charges WHERE user_id = ? AND status = 'pending' AND due_date < ?`},
	}
	for _, q := range queries {
		if err := h.DB.QueryRowContext(r.Context(), q.stmt, uid, now).Scan(q.dst); err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao calcular métricas")
			return
		}
	}
	// Soma em centavos (COALESCE para tabelas vazias).
	if err := h.DB.QueryRowContext(r.Context(),
		`SELECT COALESCE(SUM(amount_cents),0) FROM charges WHERE user_id = ? AND status = 'pending'`, uid).
		Scan(&s.Totals.AmountDue); err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao calcular valores")
		return
	}
	if err := h.DB.QueryRowContext(r.Context(),
		`SELECT COALESCE(SUM(amount_cents),0) FROM charges WHERE user_id = ? AND status = 'paid'`, uid).
		Scan(&s.Totals.AmountPaid); err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao calcular valores")
		return
	}

	// Últimas 8 cobranças com nome do cliente.
	rows, err := h.DB.QueryContext(r.Context(),
		`SELECT ch.id, c.name, ch.description, ch.amount_cents, ch.due_date, ch.status
		 FROM charges ch JOIN clients c ON c.id = ch.client_id
		 WHERE ch.user_id = ? ORDER BY ch.created_at DESC, ch.id DESC LIMIT 8`, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao listar cobranças recentes")
		return
	}
	defer rows.Close()
	s.RecentCharges = []dashboardCharge{}
	for rows.Next() {
		var dc dashboardCharge
		var due string
		if err := rows.Scan(&dc.ID, &dc.ClientName, &dc.Description, &dc.AmountCents, &due, &dc.Status); err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao ler cobranças")
			return
		}
		dc.DueDate = parseTime(due).Format("2006-01-02")
		if dc.Status == "pending" {
			if d := parseTime(due); now.After(d) {
				dc.OverdueDays = int(now.Sub(d).Hours() / 24)
			}
		}
		s.RecentCharges = append(s.RecentCharges, dc)
	}
	writeJSON(w, http.StatusOK, s)
}
