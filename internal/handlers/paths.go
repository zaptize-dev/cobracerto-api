package handlers

import (
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

// pathID extrai e valida o {id} numérico logo após o prefixo do recurso
// (ex.: /api/clients/42, /api/charges/7/pay, /api/charges/7/qr.png).
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	parts := strings.Split(strings.Trim(path.Clean(r.URL.Path), "/"), "/")
	// Prefixos possíveis: api/clients/{id}/... ou api/charges/{id}/...
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "clients" || parts[i] == "charges" {
			raw := parts[i+1]
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 {
				writeErr(w, http.StatusBadRequest, "id inválido")
				return 0, false
			}
			return id, true
		}
	}
	writeErr(w, http.StatusBadRequest, "id inválido")
	return 0, false
}

// parseTime converte strings de datetime('now') (UTC, "2006-01-02 15:04:05")
// em time.Time UTC; fallback para time.Now em formato inesperado.
func parseTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t
		}
	}
	return time.Now().UTC()
}
