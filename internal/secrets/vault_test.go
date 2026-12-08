package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVaultEncryptsAndReopensSecrets(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "llm.key")
	vault, err := NewVault(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	secret := "provider-test-secret"
	ciphertext, err := vault.Seal(secret)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if strings.Contains(ciphertext, secret) {
		t.Fatal("cifra contém o segredo original")
	}

	reopened, err := NewVault(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	plaintext, err := reopened.Open(ciphertext)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if plaintext != secret {
		t.Fatalf("Open = %q, quer o segredo original", plaintext)
	}

	raw, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != keySize {
		t.Fatalf("chave persistida tem %d bytes, quer %d", len(raw), keySize)
	}
}

func TestVaultRejectsTamperedCiphertext(t *testing.T) {
	vault, err := NewVault(filepath.Join(t.TempDir(), "llm.key"))
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := vault.Seal("secret")
	if err != nil {
		t.Fatal(err)
	}
	tampered := []byte(ciphertext)
	tampered[len(tampered)/2] ^= 1
	if _, err := vault.Open(string(tampered)); err == nil {
		t.Fatal("Open aceitou cifra adulterada")
	}
}
