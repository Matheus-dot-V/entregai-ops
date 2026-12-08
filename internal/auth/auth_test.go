package auth

import (
	"strings"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	const password = "SenhaSegura!123"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("hash sem prefixo argon2id: %q", hash)
	}
	ok, err := VerifyPassword(hash, password)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword correta = %v, %v", ok, err)
	}
	ok, err = VerifyPassword(hash, "SenhaErrada!123")
	if err != nil {
		t.Fatalf("VerifyPassword errada retornou erro: %v", err)
	}
	if ok {
		t.Fatal("senha errada aceita")
	}
	// Salt aleatorio: o mesmo texto gera hashes distintos.
	other, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if hash == other {
		t.Fatal("hashes deveriam diferir pelo salt")
	}
}

func TestVerifyPasswordRejectsMalformedHashes(t *testing.T) {
	for _, encoded := range []string{
		"",
		"texto",
		"$argon2id$v=19$m=65536,t=3,p=2$invalido",
		"$argon2id$v=19$m=65536,t=3,p=2$YWJj$",
		"$argon2i$v=19$m=65536,t=3,p=2$YWJj$ZGVm",
	} {
		ok, err := VerifyPassword(encoded, "qualquer senha")
		if ok {
			t.Fatalf("hash malformado aceito: %q", encoded)
		}
		if err == nil {
			t.Fatalf("hash malformado sem erro: %q", encoded)
		}
	}
}

func TestPasswordPolicy(t *testing.T) {
	if err := ValidatePassword("SenhaSegura!123"); err != nil {
		t.Fatalf("senha valida rejeitada: %v", err)
	}
	for _, bad := range []string{
		"",
		"curta",
		string([]byte{'a', 0, 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l'}),
		strings.Repeat("a", 129),
	} {
		if err := ValidatePassword(bad); err == nil {
			t.Fatalf("senha invalida aceita (len=%d)", len(bad))
		}
	}
	if _, err := HashPassword("curta"); err == nil {
		t.Fatal("HashPassword aceitou senha curta")
	}
}

func TestEmail(t *testing.T) {
	if got := NormalizeEmail("  Admin@Entrega.Local "); got != "admin@entrega.local" {
		t.Fatalf("NormalizeEmail = %q", got)
	}
	for _, ok := range []string{"admin@entrega.local", "a.b+tag@example.com"} {
		if err := ValidateEmail(ok); err != nil {
			t.Errorf("email valido rejeitado %q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "sem-arroba", "@example.com", "a@", "a b@example.com"} {
		if err := ValidateEmail(bad); err == nil {
			t.Errorf("email invalido aceito: %q", bad)
		}
	}
}

func TestTokens(t *testing.T) {
	a, err := NewToken(32)
	if err != nil {
		t.Fatalf("NewToken: %v", err)
	}
	b, err := NewToken(32)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("tokens repetidos")
	}
	if len(a) < 40 {
		t.Fatalf("token curto: %d", len(a))
	}
	if len(TokenHash(a)) != 64 {
		t.Fatalf("hash do token nao tem 64 hex: %q", TokenHash(a))
	}
	if TokenHash(a) == TokenHash(b) {
		t.Fatal("hashes de tokens distintos colidindo")
	}
	if TokenHash(a) != TokenHash(a) {
		t.Fatal("TokenHash nao e deterministico")
	}
}
