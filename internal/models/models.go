// Package models define os tipos de domínio do CobraCerto.
package models

import "time"

// User é um usuário da aplicação (dono da conta CobraCerto).
type User struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Password  string    `json:"-"` // hash bcrypt — nunca serializado
	CreatedAt time.Time `json:"created_at"`
}

// Client é um devedor cadastrado por um usuário.
type Client struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"-"`
	Name      string    `json:"name"`
	Phone     string    `json:"phone"` // telefone/WhatsApp em E.164 (ex.: +5511999998888)
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Status de uma cobrança.
const (
	StatusPending   = "pending"
	StatusPaid      = "paid"
	StatusCancelled = "cancelled"
)

// Charge é uma cobrança Pix emitida para um cliente.
type Charge struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"-"`
	ClientID    int64      `json:"client_id"`
	Description string     `json:"description"`
	AmountCents int64      `json:"amount_cents"`
	DueDate     time.Time  `json:"due_date"`
	Status      string     `json:"status"`
	PixPayload  string     `json:"pix_payload"`
	PaidAt      *time.Time `json:"paid_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	// Campos de exibição (não persistidos).
	ClientName  string `json:"client_name,omitempty"`
	ClientPhone string `json:"client_phone,omitempty"`
	OverdueDays int    `json:"overdue_days,omitempty"`
}

// IsOverdue indica se a cobrança está pendente e vencida.
func (c Charge) IsOverdue(now time.Time) bool {
	return c.Status == StatusPending && now.After(c.DueDate)
}
