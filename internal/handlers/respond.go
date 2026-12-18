// Package handlers concentra os handlers HTTP da API REST do CobraCerto.
package handlers

import (
	"encoding/json"
	"net/http"
)

// writeJSON serializa v como JSON com o status dado.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeErr responde um erro JSON padronizado.
func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
