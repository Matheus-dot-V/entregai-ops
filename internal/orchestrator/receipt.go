package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/messenger"
	"deliverybot/internal/notify"
	"deliverybot/internal/store"
)

// handleReceipt valida e armazena o comprovante por conteúdo (SHA-256) e
// encaminha o pedido para análise humana. O bot nunca aprova pagamento.
func (s *Service) handleReceipt(ctx context.Context, customer *domain.Customer, conv *domain.Conversation, settings *domain.StoreSettings, media *messenger.Media, now time.Time) {
	active, err := s.st.GetActiveOrderForPayment(ctx, customer.ID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.send(ctx, customer, conv, "Não encontrei nenhum pedido aguardando pagamento. Se você quer fazer um pedido, diga *cardápio* ou *fechar pedido*.", now)
			return
		}
		s.log.Error("consultar pedido para comprovante", "err", err, "customer_id", customer.ID)
		s.sendFallback(ctx, customer, conv, settings, now)
		return
	}

	data := media.Data
	if len(data) == 0 {
		s.send(ctx, customer, conv, settings.Messages["receipt_missing"], now)
		return
	}
	if int64(len(data)) > s.cfg.Bot.MaxReceiptBytes {
		s.send(ctx, customer, conv, fmt.Sprintf("O comprovante tem mais de %s. Envie uma foto ou PDF menor, por favor.",
			formatBytes(s.cfg.Bot.MaxReceiptBytes)), now)
		return
	}
	mime, ext, ok := receiptFormat(media.MIME, data)
	if !ok {
		s.send(ctx, customer, conv, "Formato de arquivo não aceito. Envie o comprovante como foto (JPG/PNG) ou PDF.", now)
		return
	}

	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	fileName := hash + ext
	if err := s.storeReceiptFile(fileName, data); err != nil {
		s.log.Error("gravar comprovante", "err", err, "customer_id", customer.ID)
		s.sendFallback(ctx, customer, conv, settings, now)
		return
	}

	payment, err := s.st.SubmitReceipt(ctx, customer.ID, store.ReceiptInput{
		SHA256:      hash,
		MIME:        mime,
		SizeBytes:   int64(len(data)),
		StorageName: fileName,
	}, now)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrNotFound):
			s.send(ctx, customer, conv, "Não encontrei um pedido aguardando pagamento para este comprovante. O prazo pode ter expirado; diga *fechar pedido* para gerar um novo.", now)
		case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrInvalidTransition):
			s.send(ctx, customer, conv, "Este pedido não está mais aguardando comprovante. Diga *status* para eu verificar a situação.", now)
		default:
			s.log.Error("registrar comprovante", "err", err, "customer_id", customer.ID, "order_id", active.ID, "mime", mime, "bytes", len(data))
			s.sendFallback(ctx, customer, conv, settings, now)
		}
		return
	}
	_ = s.st.InsertAudit(ctx, domain.AuditEntry{
		ActorType: domain.ActorCustomer, ActorID: customer.ID, ActorLabel: "cliente",
		Action: "payment.receipt_received", EntityType: "payment", EntityID: payment.ID,
		AfterJSON: fmt.Sprintf(`{"order_id":%d,"sha256":%q,"mime":%q,"size":%d}`, payment.OrderID, hash, mime, len(data)),
		CreatedAt: now,
	})
	s.pub.Publish(notify.Event{Type: "payment.receipt", At: now, Data: map[string]any{
		"payment_id": payment.ID, "order_id": payment.OrderID, "status": string(payment.Status),
	}})
	s.pub.Publish(notify.Event{Type: "order.updated", At: now, Data: map[string]any{
		"order_id": payment.OrderID, "status": string(domain.StatusPaymentReview),
	}})
	msg := settings.Messages["payment_pending"]
	if msg == "" {
		msg = "Recebi seu comprovante! Ele será analisado por uma pessoa da loja."
	}
	s.send(ctx, customer, conv, msg, now)
}

// storeReceiptFile grava o arquivo de forma atômica e idempotente. O nome é o
// próprio hash, portanto enviar o mesmo comprovante não duplica bytes no disco.
func (s *Service) storeReceiptFile(name string, data []byte) error {
	dir := s.cfg.Bot.ReceiptsDir
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return errors.New("nome de comprovante inválido")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("criar diretório de comprovantes: %w", err)
	}
	final := filepath.Join(dir, name)
	if st, err := os.Stat(final); err == nil && st.Size() == int64(len(data)) {
		return nil
	}
	tmp, err := os.CreateTemp(dir, ".receipt-*")
	if err != nil {
		return fmt.Errorf("criar arquivo temporário: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("ajustar permissão: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("gravar comprovante: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sincronizar comprovante: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("fechar comprovante: %w", err)
	}
	if err := os.Rename(tmpName, final); err != nil {
		// No Windows o rename não sobrescreve. Se o arquivo já existe com o
		// mesmo conteúdo, o resultado é o mesmo.
		if st, statErr := os.Stat(final); statErr == nil && st.Size() == int64(len(data)) {
			return nil
		}
		return fmt.Errorf("publicar comprovante: %w", err)
	}
	return nil
}

func receiptFormat(declared string, data []byte) (mime, ext string, ok bool) {
	declared = strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
	allowed := map[string]string{
		"application/pdf": ".pdf",
		"image/jpeg":      ".jpg",
		"image/png":       ".png",
		"image/webp":      ".webp",
		"image/gif":       ".gif",
		"image/heic":      ".heic",
		"image/heif":      ".heif",
	}
	if ext, found := allowed[detected]; found && detected != "image/gif" {
		return detected, ext, true
	}
	// HEIC/HEIF de celular costumam cair em application/octet-stream porque o
	// detector padrao do Go nao conhece o formato. Aceita apenas esses dois
	// tipos declarados; PDF/JPEG/PNG exigem magic bytes reconheciveis.
	if detected == "application/octet-stream" && (declared == "image/heic" || declared == "image/heif") {
		return declared, allowed[declared], true
	}
	return "", "", false
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d bytes", n)
	}
}
