// Package auth implementa registro, login e middleware JWT do CobraCerto.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type ctxKey int

const userCtxKey ctxKey = iota

// Service concentra configuração de autenticação.
type Service struct {
	jwtSecret []byte
	ttl       time.Duration
}

// Claims é o payload do token JWT.
type Claims struct {
	UserID int64  `json:"uid"`
	Email  string `json:"email"`
	jwt.RegisteredClaims
}

// New cria o serviço de autenticação. Se secret vazio, gera um aleatório
// (seguro para dev; em produção defina JWT_SECRET).
func New(secret string, ttl time.Duration) (*Service, error) {
	if secret == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		secret = hex.EncodeToString(b)
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Service{jwtSecret: []byte(secret), ttl: ttl}, nil
}

// HashPassword gera o hash bcrypt de uma senha.
func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

// CheckPassword compara senha em texto plano com o hash bcrypt.
func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// GenerateToken emite um JWT HS256 com expiração.
func (s *Service) GenerateToken(userID int64, email string) (string, error) {
	now := time.Now()
	claims := Claims{
		UserID: userID,
		Email:  email,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   email,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
			Issuer:    "cobracerto",
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.jwtSecret)
}

// ValidateToken valida assinatura e expiração, retornando os claims.
func (s *Service) ValidateToken(tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("algoritmo de assinatura inesperado")
		}
		return s.jwtSecret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("token inválido")
	}
	return claims, nil
}

// Middleware protege rotas exigindo Authorization: Bearer <jwt>.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") {
			unauth(w)
			return
		}
		claims, err := s.ValidateToken(strings.TrimPrefix(h, "Bearer "))
		if err != nil {
			unauth(w)
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// UserID extrai o ID do usuário autenticado do contexto.
func UserID(ctx context.Context) (int64, bool) {
	c, ok := ctx.Value(userCtxKey).(*Claims)
	if !ok {
		return 0, false
	}
	return c.UserID, true
}

// Email extrai o e-mail do usuário autenticado do contexto.
func Email(ctx context.Context) string {
	if c, ok := ctx.Value(userCtxKey).(*Claims); ok {
		return c.Email
	}
	return ""
}

// unauth responde 401 JSON padronizado (evita dependência cíclica com handlers).
func unauth(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"autenticação necessária"}`))
}

// ConstantTimeEqual expõe comparação em tempo constante para testes/uso interno.
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
