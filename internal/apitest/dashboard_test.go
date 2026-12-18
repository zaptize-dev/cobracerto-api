package apitest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"
)

func TestDashboardSummary(t *testing.T) {
	srv, _ := newTestServer(t)
	// Registro + token.
	res, err := http.Post(srv.URL+"/api/auth/register", "application/json",
		jsonBody(t, map[string]any{"name": "Dash", "email": "dash@test.com", "password": "senha-forte-123"}))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var reg map[string]any
	json.NewDecoder(res.Body).Decode(&reg)
	tok := reg["token"].(string)

	// Cliente + 2 cobranças (1 vencida, 1 futura) + 1 paga.
	do := func(method, path string, body any) map[string]any {
		var rdr io.Reader
		if body != nil {
			rdr = jsonBody(t, body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	c := do("POST", "/api/clients", map[string]any{"name": "Cliente Dash"})
	cid := int64(c["id"].(float64))
	overdue := time.Now().AddDate(0, 0, -3).Format("2006-01-02")
	future := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	do("POST", "/api/charges", map[string]any{"client_id": cid, "description": "Vencida", "amount": 100, "due_date": overdue})
	ch2 := do("POST", "/api/charges", map[string]any{"client_id": cid, "description": "Futura", "amount": 200, "due_date": future})
	do("POST", "/api/charges/"+itoa64(int64(ch2["id"].(float64)))+"/pay", nil)

	// Summary.
	req, _ := http.NewRequest("GET", srv.URL+"/api/dashboard/summary", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("summary: %d", resp.StatusCode)
	}
	var s struct {
		Totals struct {
			Clients    int64   `json:"clients"`
			Charges    int64   `json:"charges"`
			Pending    int64   `json:"pending"`
			Paid       int64   `json:"paid"`
			Overdue    int64   `json:"overdue"`
			AmountDue  float64 `json:"amount_due_cents"`
			AmountPaid float64 `json:"amount_paid_cents"`
		} `json:"totals"`
		RecentCharges []map[string]any `json:"recent_charges"`
	}
	json.NewDecoder(resp.Body).Decode(&s)
	if s.Totals.Clients != 1 || s.Totals.Charges != 2 || s.Totals.Paid != 1 || s.Totals.Overdue != 1 {
		t.Errorf("totais incorretos: %+v", s.Totals)
	}
	if s.Totals.AmountDue != 10000 || s.Totals.AmountPaid != 20000 {
		t.Errorf("valores incorretos: due=%v paid=%v", s.Totals.AmountDue, s.Totals.AmountPaid)
	}
	if len(s.RecentCharges) != 2 {
		t.Errorf("recent_charges: esperava 2, obtive %d", len(s.RecentCharges))
	}

	// Sem token → 401.
	resp2, err := http.Get(srv.URL + "/api/dashboard/summary")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Errorf("sem token: esperava 401, obtive %d", resp2.StatusCode)
	}
}

func jsonBody(t *testing.T, v any) io.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b)
}

func itoa64(v int64) string { return itoaImpl(v) }

func itoaImpl(v int64) string {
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
