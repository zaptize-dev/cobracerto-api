package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"cobracerto/app/internal/auth"
)

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// AuthHandler implementa registro e login com JWT.
type AuthHandler struct {
	DB   *sql.DB
	Auth *auth.Service
}

type registerReq struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Register cria um usuário (POST /api/auth/register).
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if len(req.Name) < 2 || len(req.Name) > 120 {
		writeErr(w, http.StatusBadRequest, "nome deve ter entre 2 e 120 caracteres")
		return
	}
	if !emailRe.MatchString(req.Email) {
		writeErr(w, http.StatusBadRequest, "e-mail inválido")
		return
	}
	if len(req.Password) < 8 || len(req.Password) > 72 {
		writeErr(w, http.StatusBadRequest, "senha deve ter entre 8 e 72 caracteres")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao processar senha")
		return
	}
	res, err := h.DB.ExecContext(r.Context(),
		`INSERT INTO users (name, email, password) VALUES (?, ?, ?)`,
		req.Name, req.Email, string(hash))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeErr(w, http.StatusConflict, "e-mail já cadastrado")
			return
		}
		writeErr(w, http.StatusInternalServerError, "erro ao criar usuário")
		return
	}
	id, _ := res.LastInsertId()
	token, err := h.Auth.GenerateToken(id, req.Email)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao gerar token")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token": token,
		"user":  map[string]any{"id": id, "name": req.Name, "email": req.Email},
	})
}

// Login autentica e emite JWT (POST /api/auth/login).
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	var (
		id       int64
		name     string
		password string
	)
	err := h.DB.QueryRowContext(r.Context(),
		`SELECT id, name, password FROM users WHERE email = ?`, req.Email).
		Scan(&id, &name, &password)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusUnauthorized, "credenciais inválidas")
			return
		}
		writeErr(w, http.StatusInternalServerError, "erro ao autenticar")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(password), []byte(req.Password)) != nil {
		writeErr(w, http.StatusUnauthorized, "credenciais inválidas")
		return
	}
	token, err := h.Auth.GenerateToken(id, req.Email)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao gerar token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  map[string]any{"id": id, "name": name, "email": req.Email},
	})
}
