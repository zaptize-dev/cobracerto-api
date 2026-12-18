// Package router monta o mux da API REST com middlewares de segurança.
package router

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"cobracerto/app/internal/auth"
	"cobracerto/app/internal/handlers"
	"cobracerto/app/internal/whatsapp"
)

// Deps agrupa as dependências do roteador.
type Deps struct {
	DB     *sql.DB
	Auth   *auth.Service
	Queue  *whatsapp.Queue
	PixKey string
	Logger *slog.Logger
}

// New monta o http.Handler com todas as rotas e middlewares.
func New(d Deps) http.Handler {
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}

	authH := &handlers.AuthHandler{DB: d.DB, Auth: d.Auth}
	clientH := &handlers.ClientHandler{DB: d.DB}
	dashH := &handlers.DashboardHandler{DB: d.DB}
	chargeH := &handlers.ChargeHandler{
		DB:       d.DB,
		Queue:    d.Queue,
		PixKey:   d.PixKey,
		Merchant: "CobraCerto",
		City:     "SAO PAULO",
	}

	mux := http.NewServeMux()

	// Healthcheck público.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "cobracerto-api"})
	})

	// Autenticação (pública).
	mux.HandleFunc("POST /api/auth/register", authH.Register)
	mux.HandleFunc("POST /api/auth/login", authH.Login)

	// Clientes (protegidos por JWT).
	mux.Handle("GET /api/clients", d.Auth.Middleware(http.HandlerFunc(clientH.List)))
	mux.Handle("POST /api/clients", d.Auth.Middleware(http.HandlerFunc(clientH.Create)))
	mux.Handle("GET /api/clients/{id}", d.Auth.Middleware(http.HandlerFunc(clientH.Get)))
	mux.Handle("PUT /api/clients/{id}", d.Auth.Middleware(http.HandlerFunc(clientH.Update)))
	mux.Handle("DELETE /api/clients/{id}", d.Auth.Middleware(http.HandlerFunc(clientH.Delete)))

	// Dashboard (protegido por JWT).
	mux.Handle("GET /api/dashboard/summary", d.Auth.Middleware(http.HandlerFunc(dashH.Summary)))

	// Cobranças Pix (protegidas por JWT).
	mux.Handle("POST /api/charges", d.Auth.Middleware(http.HandlerFunc(chargeH.Create)))
	mux.Handle("GET /api/charges/overdue", d.Auth.Middleware(http.HandlerFunc(chargeH.Overdue)))
	mux.Handle("POST /api/charges/remind-all", d.Auth.Middleware(http.HandlerFunc(chargeH.RemindAll)))
	mux.Handle("POST /api/charges/{id}/pay", d.Auth.Middleware(http.HandlerFunc(chargeH.Pay)))
	mux.Handle("GET /api/charges/{id}/qr.png", d.Auth.Middleware(http.HandlerFunc(chargeH.QR)))

	// 404 JSON para rotas desconhecidas da API.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "rota não encontrada"})
	})

	return securityHeaders(rateLimit(log)(logRequests(log)(mux)))
}

// securityHeaders aplica headers de segurança (OWASP) em todas as respostas.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// logRequests registra cada requisição com método, rota e duração.
func logRequests(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			log.Info("http",
				"method", r.Method,
				"path", r.URL.Path,
				"status", sw.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"remote", r.RemoteAddr)
		})
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// rateLimit aplica um limitador por IP simples (token bucket) para as rotas
// sensíveis de autenticação, mitigando força bruta.
func rateLimit(log *slog.Logger) func(http.Handler) http.Handler {
	const (
		burst  = 20 // capacidade do bucket
		refill = 1  // tokens por segundo
	)
	type bucket struct {
		tokens float64
		last   time.Time
	}
	buckets := map[string]*bucket{}
	var mu sync.Mutex

	allow := func(ip string) bool {
		mu.Lock()
		defer mu.Unlock()
		b, ok := buckets[ip]
		now := time.Now()
		if !ok {
			buckets[ip] = &bucket{tokens: burst - 1, last: now}
			return true
		}
		b.tokens += now.Sub(b.last).Seconds() * refill
		if b.tokens > burst {
			b.tokens = burst
		}
		b.last = now
		if b.tokens >= 1 {
			b.tokens--
			return true
		}
		return false
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/auth/") {
				ip := clientIP(r)
				if !allow(ip) {
					log.Warn("rate limit excedido", "ip", ip, "path", r.URL.Path)
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"error":"muitas tentativas, aguarde um momento"}`))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.IndexByte(xff, ','); i > 0 {
			return strings.TrimSpace(xff[:i])
		}
		return strings.TrimSpace(xff)
	}
	if ip, _, err := splitHostPort(r.RemoteAddr); err == nil {
		return ip
	}
	return r.RemoteAddr
}

func splitHostPort(addr string) (string, string, error) {
	i := strings.LastIndexByte(addr, ':')
	if i < 0 {
		return addr, "", nil
	}
	return addr[:i], addr[i+1:], nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
