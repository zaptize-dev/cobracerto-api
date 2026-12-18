package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"cobracerto/app/internal/auth"
	"cobracerto/app/internal/models"
)

// ClientHandler implementa o CRUD de clientes isolado por usuário.
type ClientHandler struct{ DB *sql.DB }

var phoneRe = regexp.MustCompile(`^\+?[0-9]{8,15}$`)

type clientReq struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Email string `json:"email"`
}

func (h *ClientHandler) decode(w http.ResponseWriter, r *http.Request) (clientReq, bool) {
	var req clientReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return req, false
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Phone = normalizePhone(req.Phone)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if len(req.Name) < 2 || len(req.Name) > 120 {
		writeErr(w, http.StatusBadRequest, "nome deve ter entre 2 e 120 caracteres")
		return req, false
	}
	if req.Phone != "" && !phoneRe.MatchString(req.Phone) {
		writeErr(w, http.StatusBadRequest, "telefone inválido (use formato internacional, ex.: +5511999998888)")
		return req, false
	}
	if req.Email != "" && !emailRe.MatchString(req.Email) {
		writeErr(w, http.StatusBadRequest, "e-mail inválido")
		return req, false
	}
	return req, true
}

func normalizePhone(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), " ", "")
	if p != "" && !strings.HasPrefix(p, "+") {
		p = "+" + p
	}
	return p
}

// Create adiciona um cliente (POST /api/clients).
func (h *ClientHandler) Create(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	req, ok := h.decode(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	res, err := h.DB.ExecContext(r.Context(),
		`INSERT INTO clients (user_id, name, phone, email, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		uid, req.Name, req.Phone, req.Email, now, now)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao criar cliente")
		return
	}
	id, _ := res.LastInsertId()
	c := models.Client{ID: id, UserID: uid, Name: req.Name, Phone: req.Phone, Email: req.Email, CreatedAt: now, UpdatedAt: now}
	writeJSON(w, http.StatusCreated, c)
}

// List lista os clientes do usuário autenticado (GET /api/clients).
func (h *ClientHandler) List(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	rows, err := h.DB.QueryContext(r.Context(),
		`SELECT id, name, phone, email, created_at, updated_at FROM clients WHERE user_id = ? ORDER BY name`, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao listar clientes")
		return
	}
	defer rows.Close()
	clients := []models.Client{}
	for rows.Next() {
		var c models.Client
		c.UserID = uid
		var created, updated string
		if err := rows.Scan(&c.ID, &c.Name, &c.Phone, &c.Email, &created, &updated); err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao ler clientes")
			return
		}
		c.CreatedAt = parseTime(created)
		c.UpdatedAt = parseTime(updated)
		clients = append(clients, c)
	}
	writeJSON(w, http.StatusOK, clients)
}

// Get retorna um cliente do usuário (GET /api/clients/{id}).
func (h *ClientHandler) Get(w http.ResponseWriter, r *http.Request) {
	if _, ok := auth.UserID(r.Context()); !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	h.get(w, r, id)
}

func (h *ClientHandler) get(w http.ResponseWriter, r *http.Request, id int64) {
	uid, _ := auth.UserID(r.Context())
	var c models.Client
	var created, updated string
	err := h.DB.QueryRowContext(r.Context(),
		`SELECT id, user_id, name, phone, email, created_at, updated_at FROM clients WHERE id = ? AND user_id = ?`,
		id, uid).Scan(&c.ID, &c.UserID, &c.Name, &c.Phone, &c.Email, &created, &updated)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "cliente não encontrado")
			return
		}
		writeErr(w, http.StatusInternalServerError, "erro ao ler cliente")
		return
	}
	c.CreatedAt = parseTime(created)
	c.UpdatedAt = parseTime(updated)
	writeJSON(w, http.StatusOK, c)
}

// Update altera um cliente (PUT /api/clients/{id}).
func (h *ClientHandler) Update(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	req, ok := h.decode(w, r)
	if !ok {
		return
	}
	res, err := h.DB.ExecContext(r.Context(),
		`UPDATE clients SET name = ?, phone = ?, email = ?, updated_at = ? WHERE id = ? AND user_id = ?`,
		req.Name, req.Phone, req.Email, time.Now().UTC(), id, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao atualizar cliente")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, http.StatusNotFound, "cliente não encontrado")
		return
	}
	h.get(w, r, id)
}

// Delete remove um cliente (DELETE /api/clients/{id}).
func (h *ClientHandler) Delete(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	res, err := h.DB.ExecContext(r.Context(),
		`DELETE FROM clients WHERE id = ? AND user_id = ?`, id, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao excluir cliente")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, http.StatusNotFound, "cliente não encontrado")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
