package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const keySize = 32

var errInvalidKey = errors.New("secrets: chave local inválida")

// Vault cifra segredos com uma chave local persistida ao lado do banco.
type Vault struct {
	path string
	mu   sync.Mutex
	key  []byte
}

func NewVault(path string) (*Vault, error) {
	if path == "" {
		return nil, errors.New("secrets: caminho da chave vazio")
	}
	return &Vault{path: path}, nil
}

func (v *Vault) Seal(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	key, err := v.loadKey(true)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("secrets: inicializar cifra: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("secrets: inicializar GCM: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("secrets: gerar nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), []byte("llm-api-key"))
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (v *Vault) Open(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	sealed, err := base64.RawStdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("secrets: decodificar segredo cifrado: %w", err)
	}
	key, err := v.loadKey(false)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("secrets: inicializar cifra: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("secrets: inicializar GCM: %w", err)
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errInvalidKey
	}
	nonce, body := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, body, []byte("llm-api-key"))
	if err != nil {
		return "", fmt.Errorf("secrets: abrir segredo cifrado: %w", err)
	}
	return string(plaintext), nil
}

func (v *Vault) loadKey(create bool) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.key != nil {
		return v.key, nil
	}
	key, err := os.ReadFile(v.path)
	if err == nil {
		if len(key) != keySize {
			return nil, errInvalidKey
		}
		v.key = key
		return v.key, nil
	}
	if !errors.Is(err, os.ErrNotExist) || !create {
		return nil, fmt.Errorf("secrets: ler chave local: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(v.path), 0o700); err != nil {
		return nil, fmt.Errorf("secrets: criar diretório da chave: %w", err)
	}
	key = make([]byte, keySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("secrets: gerar chave local: %w", err)
	}
	file, err := os.OpenFile(v.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		existing, readErr := os.ReadFile(v.path)
		if readErr != nil {
			return nil, fmt.Errorf("secrets: ler chave local: %w", readErr)
		}
		if len(existing) != keySize {
			return nil, errInvalidKey
		}
		v.key = existing
		return v.key, nil
	}
	if err != nil {
		return nil, fmt.Errorf("secrets: criar chave local: %w", err)
	}
	if _, err := file.Write(key); err != nil {
		_ = file.Close()
		_ = os.Remove(v.path)
		return nil, fmt.Errorf("secrets: gravar chave local: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(v.path)
		return nil, fmt.Errorf("secrets: sincronizar chave local: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("secrets: fechar chave local: %w", err)
	}
	v.key = key
	return v.key, nil
}
