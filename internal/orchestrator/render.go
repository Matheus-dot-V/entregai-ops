package orchestrator

import (
	"context"
	"fmt"
	"strings"
	"time"

	"deliverybot/internal/domain"
	"deliverybot/internal/store"
)

// truncate corta por runas preservando UTF-8.
func truncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func joinTexts(parts []string) string { return strings.Join(parts, "\n") }

func parseDBTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func joinLines(lines []string) string { return strings.Join(lines, "\n") }

// splitMessage quebra um texto longo em blocos abaixo do limite, preferindo
// quebras de linha e espaços para não cortar palavras.
func splitMessage(body string, limit int) []string {
	if limit <= 0 {
		limit = 3500
	}
	runes := []rune(body)
	if len(runes) <= limit {
		return []string{body}
	}
	var out []string
	for len(runes) > limit {
		cut := limit
		for i := limit; i > limit/2; i-- {
			if runes[i-1] == '\n' || runes[i-1] == ' ' {
				cut = i
				break
			}
		}
		chunk := strings.TrimSpace(string(runes[:cut]))
		if chunk != "" {
			out = append(out, chunk)
		}
		runes = []rune(strings.TrimSpace(string(runes[cut:])))
	}
	if len(runes) > 0 {
		out = append(out, string(runes))
	}
	return out
}

// renderMenu monta o cardápio a partir do banco, agrupado por categoria.
func (s *Service) renderMenu(ctx context.Context, settings *domain.StoreSettings) string {
	categories, err := s.st.ListCategories(ctx, false)
	if err != nil {
		s.log.Error("listar categorias", "err", err)
		return "Não consegui carregar o cardápio agora. Tente novamente em instantes."
	}
	items, _, err := s.st.ListItems(ctx, store.ItemFilter{ActiveOnly: true, Limit: 100})
	if err != nil {
		s.log.Error("listar itens", "err", err)
		return "Não consegui carregar o cardápio agora. Tente novamente em instantes."
	}
	if len(items) == 0 {
		return "O cardápio está sendo atualizado. Tente novamente em instantes ou fale com a loja."
	}
	open, reason := domain.IsStoreOpen(*settings, time.Now().UTC(), s.cfg.Location)
	var b strings.Builder
	fmt.Fprintf(&b, "*%s* — Cardápio\n", settings.StoreName)
	if !open {
		b.WriteString("\n⚠️ ")
		if reason == "" {
			reason = "a loja está fechada"
		}
		b.WriteString(strings.ToUpper(reason[:1]) + reason[1:])
		if msg := settings.Messages["closed"]; msg != "" {
			b.WriteString("\n")
			b.WriteString(msg)
		}
		b.WriteString("\n")
	}

	byCategory := make(map[int64][]domain.Item)
	for _, it := range items {
		byCategory[it.CategoryID] = append(byCategory[it.CategoryID], it)
	}
	printed := 0
	for _, cat := range categories {
		catItems := byCategory[cat.ID]
		if len(catItems) == 0 {
			continue
		}
		b.WriteString("\n*" + cat.Name + "*\n")
		for _, it := range catItems {
			if !it.Active {
				continue
			}
			line := fmt.Sprintf("• %s — %s", it.Name, domain.FormatBRL(it.PriceCents))
			if it.TrackStock && it.StockQty <= 0 {
				line += " (esgotado)"
			}
			if it.Description != "" && it.TrackStock && it.StockQty > 0 {
				line += "\n  " + truncate(domain.CleanLine(it.Description, 90), 90)
			}
			b.WriteString(line + "\n")
			printed++
			if printed >= 80 {
				break
			}
		}
		if printed >= 80 {
			b.WriteString("\n… e mais itens no cardápio.\n")
			break
		}
	}
	if printed == 0 {
		return "O cardápio está sendo atualizado. Tente novamente em instantes."
	}
	b.WriteString("\nPara montar seu pedido, diga por exemplo: *quero 1 pizza calabresa*.\n")
	b.WriteString("Depois envie seu endereço completo com CEP e diga *fechar pedido*.")
	return strings.TrimSpace(b.String())
}

func (s *Service) renderCart(view *domain.CartView) string {
	if view == nil || len(view.Items) == 0 {
		return "Seu carrinho está vazio. Diga o que você quer pedir que eu adiciono, ou peça o *cardápio*."
	}
	var b strings.Builder
	b.WriteString("*Seu carrinho*\n\n")
	for _, it := range view.Items {
		fmt.Fprintf(&b, "• %dx %s — %s\n", it.Qty, it.Name, domain.FormatBRL(it.LineTotalCents))
		for _, ex := range it.Extras {
			if ex.Qty > 0 {
				fmt.Fprintf(&b, "  + %dx %s (%s)\n", ex.Qty, ex.Name, domain.FormatBRL(ex.PriceCents*int64(ex.Qty)))
			}
		}
		if it.Notes != "" {
			b.WriteString("  obs.: " + truncate(domain.CleanLine(it.Notes, 120), 120) + "\n")
		}
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "Subtotal: %s\n", domain.FormatBRL(view.SubtotalCents))
	if view.AreaName != "" {
		fmt.Fprintf(&b, "Entrega (%s): %s\n", view.AreaName, domain.FormatBRL(view.DeliveryFeeCents))
	} else {
		b.WriteString("Entrega: informe o endereço para calcular\n")
	}
	fmt.Fprintf(&b, "*Total: %s*\n", domain.FormatBRL(view.TotalCents))
	if view.BelowMin && view.MinOrderCents > 0 {
		fmt.Fprintf(&b, "\n⚠️ Pedido mínimo: %s. Faltam %s.\n",
			domain.FormatBRL(view.MinOrderCents), domain.FormatBRL(view.MinOrderCents-view.SubtotalCents))
	}
	if len(view.Issues) > 0 {
		b.WriteString("\n⚠️ ")
		b.WriteString(strings.Join(view.Issues, "\n⚠️ "))
		b.WriteString("\n")
	}
	if !view.StoreOpen {
		b.WriteString("\nA loja está fechada no momento; você pode montar o carrinho, mas não consigo fechar o pedido agora.\n")
	}
	if view.AreaName == "" || view.Cart.Address.Empty() {
		b.WriteString("\nEnvie seu endereço completo com CEP para eu calcular a entrega.")
	} else {
		fmt.Fprintf(&b, "\nEndereço: %s", view.Cart.Address.Street)
		if view.Cart.Address.Number != "" {
			b.WriteString(", " + view.Cart.Address.Number)
		}
		if view.Cart.Address.Neighborhood != "" {
			b.WriteString(" — " + view.Cart.Address.Neighborhood)
		}
		b.WriteString("\nDiga *fechar pedido* para gerar o resumo e o PIX.")
	}
	return b.String()
}

func (s *Service) renderCheckoutSummary(ctx context.Context, customer *domain.Customer, checkout *domain.CheckoutSession, settings *domain.StoreSettings) string {
	var b strings.Builder
	open, reason := domain.IsStoreOpen(*settings, time.Now().UTC(), s.cfg.Location)
	if !open {
		if reason == "" {
			reason = "a loja está fechada"
		}
		return "Não consigo fechar o pedido agora: " + reason + ".\n\n" + settings.Messages["closed"]
	}
	b.WriteString("*Resumo do pedido*\n\n")
	if customer != nil {
		if view, err := s.st.GetCartView(ctx, customer.ID, settings, s.cfg.Location, time.Now().UTC()); err == nil {
			for _, it := range view.Items {
				fmt.Fprintf(&b, "• %dx %s — %s\n", it.Qty, it.Name, domain.FormatBRL(it.LineTotalCents))
			}
			if len(view.Items) > 0 {
				b.WriteString("\n")
			}
		}
	}
	addr := checkout.Address
	addrLine := addr.Street
	if addr.Number != "" {
		addrLine += ", " + addr.Number
	}
	if addr.Complement != "" {
		addrLine += " — " + addr.Complement
	}
	if addr.Neighborhood != "" {
		addrLine += " — " + addr.Neighborhood
	}
	if addr.CEP != "" {
		addrLine += " — CEP " + addr.CEP
	}
	if addrLine != "" {
		b.WriteString("Endereço: " + truncate(domain.CleanLine(addrLine, 300), 300) + "\n")
	}
	fmt.Fprintf(&b, "Subtotal: %s\n", domain.FormatBRL(checkout.SubtotalCents))
	fmt.Fprintf(&b, "Entrega: %s\n", domain.FormatBRL(checkout.DeliveryFeeCents))
	fmt.Fprintf(&b, "*Total: %s*\n\n", domain.FormatBRL(checkout.TotalCents))
	fmt.Fprintf(&b, "Este resumo vale por %d minutos.\n", int(time.Until(checkout.ExpiresAt).Minutes()))
	if time.Until(checkout.ExpiresAt) < time.Minute {
		b.WriteString("Este resumo vale por menos de 1 minuto.\n")
	}
	b.WriteString("Se estiver tudo certo, responda *confirmo* que eu gero o pedido e envio o PIX.")
	return b.String()
}

func (s *Service) renderOrderStatus(view *domain.OrderView) string {
	if view == nil {
		return "Não encontrei seu pedido."
	}
	o := view.Order
	var b strings.Builder
	fmt.Fprintf(&b, "*Pedido %s*\n", o.Code)
	fmt.Fprintf(&b, "Status: *%s*\n", domain.OrderStatusLabel(o.Status))
	fmt.Fprintf(&b, "Total: %s\n", domain.FormatBRL(o.TotalCents))
	if !o.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "Criado em: %s\n", o.CreatedAt.In(s.cfg.Location).Format("02/01/2006 15:04"))
	}
	if len(view.Items) > 0 {
		b.WriteString("\nItens:\n")
		for _, it := range view.Items {
			fmt.Fprintf(&b, "• %dx %s — %s\n", it.Qty, it.Name, domain.FormatBRL(it.LineTotalCents))
		}
	}
	if o.Status == domain.StatusPaymentReview && view.Payment != nil {
		b.WriteString("\nSeu comprovante está em análise por uma pessoa da loja.")
	}
	if o.Status == domain.StatusAwaitingPayment && o.ExpiresAt.After(time.Now()) {
		fmt.Fprintf(&b, "\nO PIX fica disponível até %s.", o.ExpiresAt.In(s.cfg.Location).Format("15:04"))
	}
	if view.Payment != nil && view.Payment.Status == domain.PaymentRejected && view.Payment.RejectReason != "" {
		b.WriteString("\nMotivo da recusa: " + truncate(domain.CleanLine(view.Payment.RejectReason, 200), 200))
	}
	if o.Status == domain.StatusCancelled && o.CancelReason != "" {
		b.WriteString("\nMotivo do cancelamento: " + truncate(domain.CleanLine(o.CancelReason, 200), 200))
	}
	return strings.TrimSpace(b.String())
}

func (s *Service) renderPIX(settings *domain.StoreSettings, order domain.Order) string {
	if settings.PixKey == "" {
		return "O pagamento será combinado com a loja. Envie o comprovante por aqui quando pagar."
	}
	var b strings.Builder
	b.WriteString("*Pagamento via PIX*\n")
	fmt.Fprintf(&b, "Valor: *%s*\n", domain.FormatBRL(order.TotalCents))
	fmt.Fprintf(&b, "Chave PIX: `%s`\n", settings.PixKey)
	if settings.PixHolder != "" {
		fmt.Fprintf(&b, "Favorecido: %s\n", settings.PixHolder)
	}
	if order.Code != "" {
		fmt.Fprintf(&b, "Identificador: %s\n", order.Code)
	}
	b.WriteString("\nDepois de pagar, envie a *foto ou o PDF do comprovante* por aqui. A confirmação é feita por uma pessoa da loja.")
	return b.String()
}
