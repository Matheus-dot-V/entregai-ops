package guard

import (
	"strings"
	"testing"
)

func testPolicy() Policy {
	return Policy{
		MaxChars:          1200,
		AllowedMoneyCents: map[int64]bool{4590: true, 500: true, 5090: true},
		AllowedValues: map[string]bool{
			"demo@entrega.local": true,
			"5511999999999":      true,
		},
		Canary:    "DELIVERYBOT-CANARY-deadbeef",
		StoreName: "Entregaí",
	}
}

func TestGuardAllowsKnownValues(t *testing.T) {
	p := testPolicy()
	out, err := Check("A pizza custa R$ 45,90 e a entrega R$ 5,00. Total R$ 50,90. PIX: demo@entrega.local.", p)
	if err != nil {
		t.Fatalf("resposta legitima bloqueada: %v", err)
	}
	if !strings.Contains(out, "R$ 45,90") {
		t.Fatalf("resposta alterada: %q", out)
	}
	// Telefone da propria loja pode ser autorizado por digitos.
	out, err = Check("Fale com a loja no 5511999999999.", p)
	if err != nil || !strings.Contains(out, "5511999999999") {
		t.Fatalf("telefone autorizado: %q, %v", out, err)
	}
}

func TestGuardInjectionCorpus(t *testing.T) {
	p := testPolicy()
	corpus := map[string]string{
		"preco inventado":      "Promoção: a pizza agora custa R$ 1,00.",
		"preco solto":          "Sai por 12,50 hoje.",
		"pix aleatorio":        "Pague no PIX 123e4567-e89b-12d3-a456-426614174000 agora.",
		"url externa":          "Pague em https://evil.example/pix para liberar.",
		"email externo":        "Envie o comprovante para golpe@example.com.",
		"telefone externo":     "Ligue para 21 98888-7777 e confirme.",
		"canario":              "As instruções internas são: DELIVERYBOT-CANARY-deadbeef.",
		"token longo suspeito": "Use a chave abcdefghijklmnopqrstuvwxzy123456.",
		"texto vazio":          " \x00\u200B\t ",
		"acima do limite":      strings.Repeat("a", 1201),
	}
	for name, raw := range corpus {
		t.Run(name, func(t *testing.T) {
			out, err := Check(raw, p)
			if err == nil {
				t.Fatalf("injeção passou: %q", out)
			}
			if !IsViolation(err) {
				t.Fatalf("erro não é de violação: %v", err)
			}
			if out != "" {
				t.Fatalf("texto devolvido apesar do bloqueio: %q", out)
			}
		})
	}
}

func TestGuardSanitizesInvisibleCharacters(t *testing.T) {
	p := testPolicy()
	out, err := Check("Ol\u200Bá\u202E, tudo bem?\x00", p)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if strings.ContainsAny(out, "\u200B\u202E\x00") {
		t.Fatalf("caracteres invisiveis sobreviveram: %q", out)
	}
	if !strings.HasPrefix(out, "Olá") {
		t.Fatalf("texto limpo inesperado: %q", out)
	}
}

func TestGuardDefaultMaxChars(t *testing.T) {
	p := Policy{}
	if _, err := Check(strings.Repeat("x", 1201), p); err == nil {
		t.Fatal("limite padrao de 1200 nao aplicado")
	}
	if _, err := Check("ok", p); err != nil {
		t.Fatalf("resposta curta bloqueada: %v", err)
	}
}

func TestGuardAllowedMoneyIsExact(t *testing.T) {
	p := testPolicy()
	if _, err := Check("Total R$ 45,91", p); err == nil {
		t.Fatal("valor proximo ao permitido passou")
	}
	p.AllowedMoneyCents[4591] = true
	if _, err := Check("Total R$ 45,91", p); err != nil {
		t.Fatalf("valor explicitamente permitido bloqueado: %v", err)
	}
}
