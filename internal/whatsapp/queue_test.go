package whatsapp

import (
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// safeWriter acumula linhas de log com mutex próprio (thread-safe).
type safeWriter struct {
	mu    sync.Mutex
	lines []string
	wg    sync.WaitGroup
}

func (w *safeWriter) Write(p []byte) (int, error) {
	s := strings.TrimSpace(string(p))
	if s == "" {
		return len(p), nil
	}
	w.mu.Lock()
	w.lines = append(w.lines, s)
	w.mu.Unlock()
	return len(p), nil
}

func (w *safeWriter) snapshot() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.lines...)
}

func TestQueueProcessaMensagens(t *testing.T) {
	w := &safeWriter{}
	logger := slog.New(slog.NewTextHandler(w, nil))

	q := NewQueue(2, 16, time.Millisecond, logger)
	for i := 1; i <= 5; i++ {
		if !q.Enqueue(Message{ChargeID: int64(i), Phone: "+5511999990000", ClientName: "Cliente", Text: "lembrete"}) {
			t.Fatalf("enqueue %d falhou", i)
		}
	}
	q.Close() // fecha canal, drena e aguarda workers terminarem

	joined := strings.Join(w.snapshot(), "\n")
	count := strings.Count(joined, "[whatsapp-mock] lembrete enviado")
	if count != 5 {
		t.Errorf("esperava 5 envios simulados, obtive %d\nlog:\n%s", count, joined)
	}
	if !strings.Contains(joined, "charge_id=3") {
		t.Errorf("envio da cobrança 3 não registrado no log")
	}
}

func TestEnqueueFilaCheia(t *testing.T) {
	w := &safeWriter{}
	logger := slog.New(slog.NewTextHandler(w, nil))
	q := NewQueue(1, 2, 0, logger)
	defer q.Close()
	// Buffer 2: os dois primeiros enqueues devem ser aceitos; o terceiro
	// pode ser aceito ou recusado (worker pode ter consumido), mas nunca travar.
	if !q.Enqueue(Message{}) {
		t.Error("1º enqueue deveria ser aceito")
	}
	if !q.Enqueue(Message{}) {
		t.Error("2º enqueue deveria ser aceito")
	}
	_ = q.Enqueue(Message{}) // não pode bloquear
}

func TestQueueShutdownDrenaSemPerder(t *testing.T) {
	w := &safeWriter{}
	logger := slog.New(slog.NewTextHandler(w, nil))
	q := NewQueue(2, 16, 50*time.Millisecond, logger) // latência alta: shutdown deve ignorá-la no dreno
	for i := 1; i <= 4; i++ {
		q.Enqueue(Message{ChargeID: int64(i), Text: "t"})
	}
	q.Close()
	count := strings.Count(strings.Join(w.snapshot(), "\n"), "[whatsapp-mock] lembrete enviado")
	if count != 4 {
		t.Errorf("shutdown perdeu mensagens: esperava 4, obtive %d", count)
	}
}
