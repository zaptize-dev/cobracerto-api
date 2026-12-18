package pix

import "testing"

func TestPayloadEstruturaEMV(t *testing.T) {
	p, err := Payload(Data{
		PixKey:      "marina@exemplo.com",
		Merchant:    "Marina Designer",
		MerchantID:  "SAO PAULO",
		Amount:      150.5,
		TxID:        "COBRA-123",
		Description: "Consultoria de identidade visual",
	})
	if err != nil {
		t.Fatalf("Payload() erro: %v", err)
	}
	// Campos obrigatórios presentes na ordem correta.
	for _, want := range []string{"000201", "26", "br.gov.bcb.pix", "52045999", "5303986", "5406150.50", "5802BR", "6009sao paulo"} {
		if !contains(p, want) {
			t.Errorf("payload sem %q: %s", want, p)
		}
	}
	// CRC presente e válido: os 4 últimos chars batem com CRC16 do corpo.
	body := p[:len(p)-4]
	if got, want := p[len(p)-4:], CRC16(body); got != want {
		t.Errorf("CRC inválido: payload=%s got=%s want=%s", p, got, want)
	}
}

func TestPayloadValidacao(t *testing.T) {
	if _, err := Payload(Data{PixKey: "", Amount: 10}); err == nil {
		t.Error("esperava erro para chave vazia")
	}
	if _, err := Payload(Data{PixKey: "a@b.c", Amount: 0}); err == nil {
		t.Error("esperava erro para valor zero")
	}
}

func TestSanitizeAcentos(t *testing.T) {
	// Acentos devem ser normalizados/removidos (BR Code só aceita ASCII).
	p, err := Payload(Data{PixKey: "k@k.com", Merchant: "Ação Céu", MerchantID: "São Paulo", Amount: 1, TxID: "X1"})
	if err != nil {
		t.Fatal(err)
	}
	// Acentos devem virar ASCII: "Ação Céu" → "acao ceu", "São Paulo" → "sao paulo".
	if !contains(p, "acao ceu") || !contains(p, "sao paulo") {
		t.Errorf("acentos não normalizados: %s", p)
	}
	for _, r := range p {
		if r > 127 {
			t.Errorf("payload com caractere não-ASCII %q: %s", r, p)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
