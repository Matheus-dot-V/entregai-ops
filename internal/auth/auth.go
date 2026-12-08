// Package auth implementa hash de senha Argon2id, geração de tokens e
// validação de e-mail usados pela Admin API.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory      = 64 * 1024 // KiB
	argonIterations  = 3
	argonParallelism = 2
	argonSaltLength  = 16
	argonKeyLength   = 32

	minPasswordLen = 12
	maxPasswordLen = 128
)

var b64 = base64.RawStdEncoding

// ValidatePassword aplica a política mínima de senha.
func ValidatePassword(password string) error {
	if len(password) < minPasswordLen {
		return fmt.Errorf("a senha deve ter ao menos %d caracteres", minPasswordLen)
	}
	if len(password) > maxPasswordLen {
		return fmt.Errorf("a senha deve ter no máximo %d caracteres", maxPasswordLen)
	}
	if strings.ContainsRune(password, 0) {
		return errors.New("a senha contém byte NUL")
	}
	if strings.TrimSpace(password) == "" {
		return errors.New("a senha não pode ser vazia")
	}
	return nil
}

// HashPassword devolve um hash Argon2id no formato PHC.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("gerar salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonParallelism, argonKeyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonIterations, argonParallelism,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword compara a senha com um hash PHC em tempo constante.
func VerifyPassword(encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("hash de senha em formato inválido")
	}
	version, err := strconv.Atoi(strings.TrimPrefix(parts[2], "v="))
	if err != nil || version != argon2.Version {
		return false, errors.New("versão de Argon2 não suportada")
	}
	var memory uint32
	var iterations uint32
	var parallelism uint8
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return false, errors.New("parâmetros de Argon2 inválidos")
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return false, errors.New("parâmetros de Argon2 inválidos")
		}
		switch k {
		case "m":
			memory = uint32(n)
		case "t":
			iterations = uint32(n)
		case "p":
			parallelism = uint8(n)
		}
	}
	if memory == 0 || iterations == 0 || parallelism == 0 {
		return false, errors.New("parâmetros de Argon2 ausentes")
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, errors.New("salt inválido")
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, errors.New("hash inválido")
	}
	got := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(want)))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, nil
	}
	return true, nil
}

// dummyHash é usado no login para gastar o mesmo tempo quando o e-mail não
// existe, reduzindo enumeração de usuários por temporização.
var dummyHash string

func init() {
	salt := []byte("deliverybot-dummy-salt-0001")
	key := argon2.IDKey([]byte("senha-inexistente"), salt, argonIterations, argonMemory, argonParallelism, argonKeyLength)
	dummyHash = fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonIterations, argonParallelism,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

// BurnPasswordTime executa a verificação contra um hash descartável.
func BurnPasswordTime(password string) { _, _ = VerifyPassword(dummyHash, password) }

// NewToken gera n bytes aleatórios em base64url sem padding.
func NewToken(n int) (string, error) {
	if n < 16 || n > 128 {
		return "", errors.New("tamanho de token inválido")
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("gerar token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// TokenHash devolve SHA-256 hex do token de sessão.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NormalizeEmail remove espaços e coloca em minúsculas.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// ValidateEmail valida formato e tamanho de e-mail.
func ValidateEmail(email string) error {
	email = NormalizeEmail(email)
	if email == "" || len(email) > 254 {
		return errors.New("e-mail inválido")
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return errors.New("e-mail inválido")
	}
	if !strings.Contains(email, "@") || strings.HasPrefix(email, "@") || strings.HasSuffix(email, "@") {
		return errors.New("e-mail inválido")
	}
	return nil
}
