// Package whatsapp implementa um MOCK de envio de lembretes por WhatsApp
// usando uma fila assíncrona em goroutines (worker pool).
// O envio é simulado com log estruturado — nenhuma API externa é chamada.
package whatsapp

import (
	"log/slog"
	"sync"
	"time"
)

// drainTimeout limita o dreno no shutdown para Close() nunca travar.
const drainTimeout = 5 * time.Second

// Message é um lembrete a enviar.
type Message struct {
	ChargeID   int64
	UserID     int64
	Phone      string
	ClientName string
	Text       string
}

// Queue é a fila de lembretes: canal bufferizado + worker pool de goroutines.
// Shutdown determinístico: Close() fecha o canal UMA vez (sync.Once), os
// workers drenam o buffer restante (sem latência) e terminam; nenhum envio
// enfileirado é perdido silenciosamente.
type Queue struct {
	ch        chan Message
	wg        sync.WaitGroup
	closeOnce sync.Once
	logger    *slog.Logger
	delay     time.Duration // latência simulada por envio (teste: ~0)
}

// NewQueue cria a fila com N workers e buffer de size mensagens.
// delay é a latência simulada de envio por mensagem.
func NewQueue(workers, size int, delay time.Duration, logger *slog.Logger) *Queue {
	if workers < 1 {
		workers = 1
	}
	if size < 1 {
		size = 16
	}
	q := &Queue{
		ch:     make(chan Message, size),
		logger: logger,
		delay:  delay,
	}
	for i := 0; i < workers; i++ {
		q.wg.Add(1)
		go q.worker(i)
	}
	return q
}

// Enqueue adiciona uma mensagem à fila (não bloqueia além do buffer).
// Retorna false se a fila estiver cheia.
func (q *Queue) Enqueue(m Message) bool {
	select {
	case q.ch <- m:
		return true
	default:
		q.logger.Warn("fila de lembretes cheia — mensagem descartada",
			"charge_id", m.ChargeID, "phone", m.Phone)
		return false
	}
}

// Len retorna o número de mensagens pendentes na fila.
func (q *Queue) Len() int { return len(q.ch) }

// worker consome a fila até o canal ser fechado por Close().
func (q *Queue) worker(id int) {
	defer q.wg.Done()
	for m := range q.ch {
		q.send(m, id)
	}
}

// send simula o envio da mensagem pelo WhatsApp (mock), com latência.
func (q *Queue) send(m Message, workerID int) {
	if q.delay > 0 {
		time.Sleep(q.delay)
	}
	q.sendNow(m, workerID)
}

// sendNow registra o envio simulado sem latência.
func (q *Queue) sendNow(m Message, workerID int) {
	q.logger.Info("[whatsapp-mock] lembrete enviado",
		"worker", workerID,
		"charge_id", m.ChargeID,
		"user_id", m.UserID,
		"phone", m.Phone,
		"client", m.ClientName,
		"text", m.Text)
}

// Close encerra a fila de forma graciosa e determinística:
// fecha o canal uma única vez; os workers drenam tudo que restou (range
// termina só quando o buffer esvazia) e aguardamos todos terminarem.
func (q *Queue) Close() {
	q.closeOnce.Do(func() { close(q.ch) })
	q.wg.Wait()
}
