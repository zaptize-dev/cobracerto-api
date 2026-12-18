// Package pix gera payloads Pix estáticos no formato BR Code (EMV® MPM)
// conforme a Especificação Pix do BACEN, com CRC16-CCFF (polinômio 0x1021).
package pix

import (
	"fmt"
	"strings"
)

// Dados para montagem do payload Pix copia-e-cola.
type Data struct {
	PixKey      string  // chave Pix (CPF, e-mail, telefone ou aleatória)
	Merchant    string  // nome do recebedor (máx. 25 chars, sem acentuação obrigatória)
	MerchantID  string  // cidade do recebedor (máx. 15 chars)
	Amount      float64 // valor em R$ (> 0)
	TxID        string  // identificador da transação (máx. 25 chars, alfanumérico)
	Description string  // descrição (opcional, máx. 99 chars)
}

// Payload monta o BR Code EMV completo com CRC16 no final.
func Payload(d Data) (string, error) {
	if d.PixKey == "" {
		return "", fmt.Errorf("pix: chave do recebedor é obrigatória")
	}
	if d.Amount <= 0 {
		return "", fmt.Errorf("pix: valor deve ser maior que zero")
	}
	txID := sanitize(d.TxID, 25)
	if txID == "" {
		txID = "***"
	}

	var b strings.Builder
	// 00 — Payload Format Indicator
	add(&b, "00", "01")
	// 26 — Merchant Account Information (Pix)
	var mai strings.Builder
	add(&mai, "00", "br.gov.bcb.pix") // GUI
	add(&mai, "01", d.PixKey)
	add(&b, "26", mai.String())
	// 52 — Merchant Category Code (serviços)
	add(&b, "52", "5999")
	// 53 — Transaction Currency (986 = BRL)
	add(&b, "53", "986")
	// 54 — Transaction Amount
	add(&b, "54", formatAmount(d.Amount))
	// 58 — Country (BR)
	add(&b, "58", "BR")
	// 59 — Merchant Name
	add(&b, "59", sanitize(d.Merchant, 25))
	// 60 — Merchant City
	add(&b, "60", sanitize(d.MerchantID, 15))
	// 62 — Additional Data Field Template
	var adt strings.Builder
	add(&adt, "05", txID)
	if desc := sanitize(d.Description, 99); desc != "" {
		add(&adt, "08", desc) // Reference Label (BR Code "unstructured" não exige; 08 é opcional)
	}
	add(&b, "62", adt.String())
	// 63 — CRC16 (placeholder "6304" + cálculo sobre tudo até aqui)
	body := b.String() + "6304"
	return body + CRC16(body), nil
}

// add escreve um campo EMV: ID (2 dígitos) + tamanho (2 dígitos) + valor.
func add(b *strings.Builder, id, value string) {
	fmt.Fprintf(b, "%s%02d%s", id, len(value), value)
}

// formatAmount formata o valor com 2 casas decimais e ponto (ex.: "150.00").
func formatAmount(v float64) string {
	return fmt.Sprintf("%.2f", v)
}

// asciiFold normaliza acentos para ASCII (BR Code só permite ASCII impressível).
var asciiFold = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
	"é", "e", "ê", "e", "ë", "e",
	"í", "i", "î", "i", "ï", "i",
	"ó", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "û", "u", "ü", "u",
	"ç", "c", "ñ", "n",
	"Á", "A", "À", "A", "Â", "A", "Ã", "A", "Ä", "A",
	"É", "E", "Ê", "E", "Ë", "E",
	"Í", "I", "Î", "I", "Ï", "I",
	"Ó", "O", "Ô", "O", "Õ", "O", "Ö", "O",
	"Ú", "U", "Û", "U", "Ü", "U",
	"Ç", "C", "Ñ", "N",
)

// sanitize normaliza acentos, remove caracteres inválidos para o BR Code e trunca.
func sanitize(s string, max int) string {
	s = asciiFold.Replace(strings.ToLower(s))
	var out strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == ' ' {
			out.WriteRune(r)
		}
	}
	res := out.String()
	if len(res) > max {
		res = res[:max]
	}
	return res
}

// CRC16 calcula o CRC16-CCFF (poly 0x1021, init 0xFFFF) sobre o payload.
func CRC16(payload string) string {
	crc := uint16(0xFFFF)
	for i := 0; i < len(payload); i++ {
		crc ^= uint16(payload[i]) << 8
		for j := 0; j < 8; j++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return fmt.Sprintf("%04X", crc)
}
