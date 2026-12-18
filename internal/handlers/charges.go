package handlers

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"

	"cobracerto/app/internal/auth"
	"cobracerto/app/internal/models"
	"cobracerto/app/internal/pix"
	"cobracerto/app/internal/whatsapp"
)

// ChargeHandler implementa criação de cobranças Pix, registro de pagamento
// e painel de cobranças em atraso, além do disparo de lembretes na fila.
type ChargeHandler struct {
	DB       *sql.DB
	Queue    *whatsapp.Queue
	PixKey   string // chave Pix do recebedor (configuração do usuário dono da conta)
	Merchant string // nome exibido no BR Code
	City     string // cidade exibida no BR Code
}

type chargeReq struct {
	ClientID    int64   `json:"client_id"`
	Description string  `json:"description"`
	Amount      float64 `json:"amount"`
	DueDate     string  `json:"due_date"` // YYYY-MM-DD
}

// Create gera uma cobrança Pix com payload BR Code + QR Code PNG (POST /api/charges).
func (h *ChargeHandler) Create(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	var req chargeReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	req.Description = strings.TrimSpace(req.Description)
	if len(req.Description) < 2 || len(req.Description) > 99 {
		writeErr(w, http.StatusBadRequest, "descrição deve ter entre 2 e 99 caracteres")
		return
	}
	if req.ClientID <= 0 {
		writeErr(w, http.StatusBadRequest, "client_id é obrigatório")
		return
	}
	if req.Amount <= 0 || req.Amount > 9999999 {
		writeErr(w, http.StatusBadRequest, "valor deve ser positivo")
		return
	}
	due, err := time.ParseInLocation("2006-01-02", req.DueDate, time.UTC)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "due_date deve estar no formato YYYY-MM-DD")
		return
	}
	// Cliente precisa existir e pertencer ao usuário autenticado.
	var client models.Client
	err = h.DB.QueryRowContext(r.Context(),
		`SELECT id, name, phone FROM clients WHERE id = ? AND user_id = ?`, req.ClientID, uid).
		Scan(&client.ID, &client.Name, &client.Phone)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "cliente não encontrado")
			return
		}
		writeErr(w, http.StatusInternalServerError, "erro ao validar cliente")
		return
	}

	payload, err := pix.Payload(pix.Data{
		PixKey:      h.PixKey,
		Merchant:    h.Merchant,
		MerchantID:  h.City,
		Amount:      math.Round(req.Amount*100) / 100,
		TxID:        fmt.Sprintf("COBRACERTO%d", time.Now().UnixNano()),
		Description: req.Description,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao gerar payload Pix")
		return
	}
	// QR Code estático PNG gerado localmente (skip2/go-qrcode).
	qrPNG, err := qrcode.Encode(payload, qrcode.Medium, 256)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao gerar QR Code")
		return
	}

	now := time.Now().UTC()
	res, err := h.DB.ExecContext(r.Context(),
		`INSERT INTO charges (user_id, client_id, description, amount_cents, due_date, status, pix_payload, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 'pending', ?, ?, ?)`,
		uid, req.ClientID, req.Description, int64(math.Round(req.Amount*100)), due, payload, now, now)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao criar cobrança")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":            id,
		"client_id":     req.ClientID,
		"client_name":   client.Name,
		"description":   req.Description,
		"amount_cents":  int64(math.Round(req.Amount * 100)),
		"due_date":      due.Format("2006-01-02"),
		"status":        models.StatusPending,
		"pix_payload":   payload,
		"qr_png_base64": base64.StdEncoding.EncodeToString(qrPNG),
		"qr_url":        fmt.Sprintf("/api/charges/%d/qr.png", id),
	})
}

// QR serve o PNG do QR Code da cobrança (GET /api/charges/{id}/qr.png).
func (h *ChargeHandler) QR(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var payload string
	err := h.DB.QueryRowContext(r.Context(),
		`SELECT pix_payload FROM charges WHERE id = ? AND user_id = ?`, id, uid).Scan(&payload)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "cobrança não encontrada")
			return
		}
		writeErr(w, http.StatusInternalServerError, "erro ao ler cobrança")
		return
	}
	qrPNG, err := qrcode.Encode(payload, qrcode.Medium, 256)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao gerar QR Code")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(qrPNG)
}

// Pay marca a cobrança como paga (POST /api/charges/{id}/pay).
func (h *ChargeHandler) Pay(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	res, err := h.DB.ExecContext(r.Context(),
		`UPDATE charges SET status = 'paid', paid_at = ?, updated_at = ? WHERE id = ? AND user_id = ? AND status = 'pending'`,
		now, now, id, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao registrar pagamento")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Distingue inexistente de já paga/cancelada.
		var status string
		if e := h.DB.QueryRowContext(r.Context(),
			`SELECT status FROM charges WHERE id = ? AND user_id = ?`, id, uid).Scan(&status); e != nil {
			writeErr(w, http.StatusNotFound, "cobrança não encontrada")
			return
		}
		writeErr(w, http.StatusConflict, "cobrança já está com status '"+status+"'")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": models.StatusPaid, "paid_at": now})
}

// Overdue lista cobranças vencidas e pendentes do usuário (GET /api/charges/overdue).
func (h *ChargeHandler) Overdue(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	now := time.Now().UTC()
	rows, err := h.DB.QueryContext(r.Context(),
		`SELECT ch.id, ch.client_id, ch.description, ch.amount_cents, ch.due_date, ch.status, ch.pix_payload,
		        ch.paid_at, ch.created_at, ch.updated_at, c.name, c.phone
		 FROM charges ch JOIN clients c ON c.id = ch.client_id
		 WHERE ch.user_id = ? AND ch.status = 'pending' AND ch.due_date < ?
		 ORDER BY ch.due_date`, uid, now)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao listar cobranças em atraso")
		return
	}
	defer rows.Close()
	out := []models.Charge{}
	for rows.Next() {
		var c models.Charge
		var paidAt sql.NullString
		var created, updated, due string
		if err := rows.Scan(&c.ID, &c.ClientID, &c.Description, &c.AmountCents, &due, &c.Status,
			&c.PixPayload, &paidAt, &created, &updated, &c.ClientName, &c.ClientPhone); err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao ler cobranças")
			return
		}
		c.UserID = uid
		c.DueDate = parseTime(due)
		c.CreatedAt = parseTime(created)
		c.UpdatedAt = parseTime(updated)
		if paidAt.Valid {
			t := parseTime(paidAt.String)
			c.PaidAt = &t
		}
		c.OverdueDays = int(now.Sub(c.DueDate).Hours() / 24)
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, out)
}

// Remind agenda lembretes de todas as cobranças em atraso na fila WhatsApp (POST /api/charges/remind-all).
func (h *ChargeHandler) RemindAll(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UserID(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "não autenticado")
		return
	}
	now := time.Now().UTC()
	rows, err := h.DB.QueryContext(r.Context(),
		`SELECT ch.id, c.name, c.phone FROM charges ch JOIN clients c ON c.id = ch.client_id
		 WHERE ch.user_id = ? AND ch.status = 'pending' AND ch.due_date < ?`, uid, now)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao listar cobranças")
		return
	}
	defer rows.Close()
	scheduled := 0
	for rows.Next() {
		var id int64
		var name, phone string
		if err := rows.Scan(&id, &name, &phone); err != nil {
			continue
		}
		if phone == "" {
			continue // sem WhatsApp cadastrado — não há o que enviar
		}
		h.Queue.Enqueue(whatsapp.Message{
			ChargeID:   id,
			UserID:     uid,
			Phone:      phone,
			ClientName: name,
			Text:       fmt.Sprintf("Lembrete automático CobraCerto: sua cobrança #%d está em atraso. Pix copia-e-cola disponível.", id),
		})
		scheduled++
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"scheduled": scheduled, "queue_length": h.Queue.Len()})
}
