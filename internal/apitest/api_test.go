package apitest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cobracerto/app/internal/auth"
	"cobracerto/app/internal/db"
	"cobracerto/app/internal/pix"
	"cobracerto/app/internal/router"
	"cobracerto/app/internal/whatsapp"
)

// newTestServer sobe a API completa com banco SQLite em memória.
func newTestServer(t *testing.T) (*httptest.Server, *whatsapp.Queue) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("abrir db: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	authSvc, err := auth.New("segredo-de-teste", time.Hour)
	if err != nil {
		t.Fatalf("auth: %v", err)
	}
	queue := whatsapp.NewQueue(2, 32, time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(queue.Close)

	srv := httptest.NewServer(router.New(router.Deps{
		DB:     database,
		Auth:   authSvc,
		Queue:  queue,
		PixKey: "marina@exemplo.com",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}))
	t.Cleanup(srv.Close)
	return srv, queue
}

func doJSON(t *testing.T, method, url, token string, body any) (int, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	data, _ := io.ReadAll(res.Body)
	if len(data) > 0 {
		_ = json.Unmarshal(data, &out)
	}
	return res.StatusCode, out
}

func registerUser(t *testing.T, srv *httptest.Server, name, email, pw string) string {
	t.Helper()
	status, body := doJSON(t, "POST", srv.URL+"/api/auth/register", "", map[string]any{
		"name": name, "email": email, "password": pw,
	})
	if status != http.StatusCreated {
		t.Fatalf("register %s: status %d body %v", email, status, body)
	}
	tok, _ := body["token"].(string)
	if tok == "" {
		t.Fatalf("register sem token: %v", body)
	}
	return tok
}

func TestHealthz(t *testing.T) {
	srv, _ := newTestServer(t)
	res, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("healthz: %d", res.StatusCode)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("header de segurança ausente")
	}
}

func TestAuthFluxo(t *testing.T) {
	srv, _ := newTestServer(t)

	// Registro válido (token retornado é usado nos testes de rota protegida).
	_ = registerUser(t, srv, "Marina Silva", "marina@teste.com", "senha-forte-123")

	// E-mail duplicado → 409.
	if st, _ := doJSON(t, "POST", srv.URL+"/api/auth/register", "", map[string]any{
		"name": "Outra", "email": "marina@teste.com", "password": "senha-forte-123",
	}); st != http.StatusConflict {
		t.Errorf("duplicado: esperava 409, obtive %d", st)
	}

	// Senha fraca → 400.
	if st, _ := doJSON(t, "POST", srv.URL+"/api/auth/register", "", map[string]any{
		"name": "Fraca", "email": "fraca@teste.com", "password": "123",
	}); st != http.StatusBadRequest {
		t.Errorf("senha fraca: esperava 400, obtive %d", st)
	}

	// Login válido.
	st, body := doJSON(t, "POST", srv.URL+"/api/auth/login", "", map[string]any{
		"email": "marina@teste.com", "password": "senha-forte-123",
	})
	if st != http.StatusOK || body["token"] == nil {
		t.Errorf("login: %d %v", st, body)
	}

	// Login com senha errada → 401.
	if st, _ := doJSON(t, "POST", srv.URL+"/api/auth/login", "", map[string]any{
		"email": "marina@teste.com", "password": "errada12345",
	}); st != http.StatusUnauthorized {
		t.Errorf("senha errada: esperava 401, obtive %d", st)
	}

	// Token inválido em rota protegida → 401.
	if st, _ := doJSON(t, "GET", srv.URL+"/api/clients", "abc.def.ghi", ""); st != http.StatusUnauthorized {
		t.Errorf("token inválido: esperava 401, obtive %d", st)
	}
	// Sem token → 401.
	if st, _ := doJSON(t, "GET", srv.URL+"/api/clients", "", ""); st != http.StatusUnauthorized {
		t.Errorf("sem token: esperava 401, obtive %d", st)
	}
}

func TestClientsCRUD(t *testing.T) {
	srv, _ := newTestServer(t)
	tok := registerUser(t, srv, "Marina", "marina2@teste.com", "senha-forte-123")

	// Create.
	st, c := doJSON(t, "POST", srv.URL+"/api/clients", tok, map[string]any{
		"name": "João Cliente", "phone": "+5511988887777", "email": "joao@cliente.com",
	})
	if st != http.StatusCreated {
		t.Fatalf("create: %d %v", st, c)
	}
	id := int64(c["id"].(float64))

	// Get.
	st, c = doJSON(t, "GET", srv.URL+"/api/clients/"+itoa(id), tok, nil)
	if st != http.StatusOK || c["name"] != "João Cliente" {
		t.Errorf("get: %d %v", st, c)
	}

	// Update.
	st, c = doJSON(t, "PUT", srv.URL+"/api/clients/"+itoa(id), tok, map[string]any{
		"name": "João Atualizado", "phone": "+5511977776666", "email": "joao@cliente.com",
	})
	if st != http.StatusOK || c["name"] != "João Atualizado" {
		t.Errorf("update: %d %v", st, c)
	}

	// List (retorna array JSON — decodifica via request direto).
	reqList, _ := http.NewRequest("GET", srv.URL+"/api/clients", nil)
	reqList.Header.Set("Authorization", "Bearer "+tok)
	resList, err := http.DefaultClient.Do(reqList)
	if err != nil {
		t.Fatal(err)
	}
	defer resList.Body.Close()
	var clientsArr []map[string]any
	if err := json.NewDecoder(resList.Body).Decode(&clientsArr); err != nil {
		t.Fatalf("list decode: %v", err)
	}
	if resList.StatusCode != http.StatusOK || len(clientsArr) != 1 {
		t.Errorf("list: %d len=%d", resList.StatusCode, len(clientsArr))
	}

	// Delete.
	st, _ = doJSON(t, "DELETE", srv.URL+"/api/clients/"+itoa(id), tok, nil)
	if st != http.StatusOK {
		t.Errorf("delete: %d", st)
	}
	// Get após delete → 404.
	if st, _ := doJSON(t, "GET", srv.URL+"/api/clients/"+itoa(id), tok, nil); st != http.StatusNotFound {
		t.Errorf("get pós-delete: esperava 404, obtive %d", st)
	}

	// Telefone inválido → 400.
	if st, _ := doJSON(t, "POST", srv.URL+"/api/clients", tok, map[string]any{
		"name": "Bad Phone", "phone": "abc",
	}); st != http.StatusBadRequest {
		t.Errorf("telefone inválido: esperava 400, obtive %d", st)
	}
}

func TestIsolamentoEntreUsuarios(t *testing.T) {
	srv, _ := newTestServer(t)
	tokA := registerUser(t, srv, "Usuario A", "a@teste.com", "senha-forte-123")
	tokB := registerUser(t, srv, "Usuario B", "b@teste.com", "senha-forte-123")

	st, c := doJSON(t, "POST", srv.URL+"/api/clients", tokA, map[string]any{"name": "Cliente do A"})
	if st != http.StatusCreated {
		t.Fatalf("create A: %d", st)
	}
	id := int64(c["id"].(float64))

	// B não pode ver/editar/excluir cliente de A.
	if st, _ := doJSON(t, "GET", srv.URL+"/api/clients/"+itoa(id), tokB, nil); st != http.StatusNotFound {
		t.Errorf("B GET cliente de A: esperava 404, obtive %d", st)
	}
	if st, _ := doJSON(t, "PUT", srv.URL+"/api/clients/"+itoa(id), tokB, map[string]any{"name": "Hack"}); st != http.StatusNotFound {
		t.Errorf("B PUT cliente de A: esperava 404, obtive %d", st)
	}
	if st, _ := doJSON(t, "DELETE", srv.URL+"/api/clients/"+itoa(id), tokB, nil); st != http.StatusNotFound {
		t.Errorf("B DELETE cliente de A: esperava 404, obtive %d", st)
	}
}

func TestChargesPixFluxoCompleto(t *testing.T) {
	srv, queue := newTestServer(t)
	tok := registerUser(t, srv, "Marina Pix", "pix@teste.com", "senha-forte-123")

	// Cliente com vencimento já passado: cria cobrança com due_date ontem.
	st, c := doJSON(t, "POST", srv.URL+"/api/clients", tok, map[string]any{
		"name": "Devedor Silva", "phone": "+5511966665555",
	})
	if st != http.StatusCreated {
		t.Fatalf("create client: %d", st)
	}
	clientID := int64(c["id"].(float64))

	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	st, charge := doJSON(t, "POST", srv.URL+"/api/charges", tok, map[string]any{
		"client_id": clientID, "description": "Consultoria de marca", "amount": 250.75, "due_date": yesterday,
	})
	if st != http.StatusCreated {
		t.Fatalf("create charge: %d %v", st, charge)
	}
	chargeID := int64(charge["id"].(float64))

	// Payload EMV válido: começa com 000201 e CRC confere.
	payload, _ := charge["pix_payload"].(string)
	if !strings.HasPrefix(payload, "000201") {
		t.Errorf("payload não é BR Code: %s", payload)
	}
	body := payload[:len(payload)-4]
	if got, want := payload[len(payload)-4:], pix.CRC16(body); got != want {
		t.Errorf("CRC inválido: %s != %s", got, want)
	}
	if !strings.Contains(payload, "br.gov.bcb.pix") || !strings.Contains(payload, "5406250.75") {
		t.Errorf("payload sem campos obrigatórios: %s", payload)
	}

	// QR PNG local: GET /api/charges/{id}/qr.png deve retornar image/png.
	req, _ := http.NewRequest("GET", srv.URL+"/api/charges/"+itoa(chargeID)+"/qr.png", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("qr.png: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	png, _ := io.ReadAll(res.Body)
	if len(png) < 50 || string(png[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Error("qr.png não é um PNG válido")
	}

	// Painel de atraso: cobrança de ontem deve aparecer (array JSON).
	req2, _ := http.NewRequest("GET", srv.URL+"/api/charges/overdue", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	res2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	var arr []map[string]any
	json.NewDecoder(res2.Body).Decode(&arr)
	if len(arr) != 1 {
		t.Fatalf("overdue: esperava 1 cobrança, obtive %d", len(arr))
	}
	if arr[0]["client_name"] != "Devedor Silva" {
		t.Errorf("overdue client_name: %v", arr[0]["client_name"])
	}

	// Lembretes: enfileira 1 mensagem para o Devedor.
	st, rem := doJSON(t, "POST", srv.URL+"/api/charges/remind-all", tok, nil)
	if st != http.StatusAccepted {
		t.Fatalf("remind-all: %d %v", st, rem)
	}
	if rem["scheduled"].(float64) != 1 {
		t.Errorf("remind-all scheduled: %v", rem)
	}
	// Aguarda a fila processar (mock log).
	deadline := time.Now().Add(2 * time.Second)
	for queue.Len() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	// Marcar como paga.
	st, paid := doJSON(t, "POST", srv.URL+"/api/charges/"+itoa(chargeID)+"/pay", tok, nil)
	if st != http.StatusOK || paid["status"] != "paid" {
		t.Fatalf("pay: %d %v", st, paid)
	}
	// Pagar de novo → 409.
	if st, _ := doJSON(t, "POST", srv.URL+"/api/charges/"+itoa(chargeID)+"/pay", tok, nil); st != http.StatusConflict {
		t.Errorf("pay duplicado: esperava 409, obtive %d", st)
	}
	// Após pagar, overdue fica vazio.
	req3, _ := http.NewRequest("GET", srv.URL+"/api/charges/overdue", nil)
	req3.Header.Set("Authorization", "Bearer "+tok)
	res3, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	defer res3.Body.Close()
	var arr2 []map[string]any
	json.NewDecoder(res3.Body).Decode(&arr2)
	if len(arr2) != 0 {
		t.Errorf("overdue pós-pagamento: esperava vazio, obtive %d", len(arr2))
	}

	// Valor inválido → 400.
	if st, _ := doJSON(t, "POST", srv.URL+"/api/charges", tok, map[string]any{
		"client_id": clientID, "description": "Teste", "amount": -5, "due_date": "2030-01-01",
	}); st != http.StatusBadRequest {
		t.Errorf("valor negativo: esperava 400, obtive %d", st)
	}
}

func TestRateLimitAuth(t *testing.T) {
	srv, _ := newTestServer(t)
	// 25 logins seguidos com senha errada: após o burst (20) deve retornar 429.
	got429 := false
	for i := 0; i < 25; i++ {
		st, _ := doJSON(t, "POST", srv.URL+"/api/auth/login", "", map[string]any{
			"email": "ninguem@teste.com", "password": "senha-forte-123",
		})
		if st == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Error("rate limit não disparou após 20 tentativas")
	}
}

// Garante que o banco de teste está íntegro (sanity de migrations).
func TestMigrationsApplied(t *testing.T) {
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Errorf("esperava 5 migrations, obtive %d", n)
	}
	// Sanity: tabela users existe e aceita insert.
	if _, err := database.Exec(`INSERT INTO users (name, email, password) VALUES ('t','t@t.com','x')`); err != nil {
		t.Fatal(err)
	}
	var _ *sql.DB = database
	var _ context.Context
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}
