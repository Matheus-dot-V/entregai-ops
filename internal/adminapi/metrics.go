package adminapi

import (
	"net/http"
	"time"

	"deliverybot/internal/domain"
)

func (s *Server) dayRange(w http.ResponseWriter, r *http.Request) (from, to time.Time, days int, ok bool) {
	days = queryInt(r, "days", 30)
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	now := time.Now().UTC().In(s.cfg.Location)
	to = time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, s.cfg.Location)
	from = to.AddDate(0, 0, -(days - 1))
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, s.cfg.Location)
	var err error
	if rawFrom, errFrom := queryTime(r, "from"); errFrom == nil && !rawFrom.IsZero() {
		from = rawFrom.In(s.cfg.Location)
	} else if errFrom != nil {
		err = errFrom
	}
	if rawTo, errTo := queryTime(r, "to"); errTo == nil && !rawTo.IsZero() {
		to = rawTo.In(s.cfg.Location).Add(24*time.Hour - time.Nanosecond)
	} else if errTo != nil {
		err = errTo
	}
	if err != nil {
		s.fail(w, err)
		return time.Time{}, time.Time{}, 0, false
	}
	if to.Before(from) {
		s.fail(w, domain.Invalid("to", "intervalo inválido"))
		return time.Time{}, time.Time{}, 0, false
	}
	return from, to, days, true
}

func (s *Server) handleMetricsOverview(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	local := now.In(s.cfg.Location)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.cfg.Location).UTC()
	today, err := s.st.SummarySince(r.Context(), dayStart)
	if err != nil {
		s.fail(w, err)
		return
	}
	weekStart := dayStart.AddDate(0, 0, -6)
	week, err := s.st.SummarySince(r.Context(), weekStart)
	if err != nil {
		s.fail(w, err)
		return
	}
	monthStart := dayStart.AddDate(0, 0, -29)
	month, err := s.st.SummarySince(r.Context(), monthStart)
	if err != nil {
		s.fail(w, err)
		return
	}
	orderCounts, err := s.st.OrderCounts(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	paymentCounts, err := s.st.PaymentCounts(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	customers, err := s.st.CountCustomers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	var openOrders int64
	for _, st := range []string{"awaiting_payment", "payment_review", "paid_confirmed", "preparing", "out_for_delivery"} {
		n, err := s.st.CountOrdersByStatus(r.Context(), st)
		if err != nil {
			s.fail(w, err)
			return
		}
		openOrders += n
	}
	queueLen := 0
	if s.bot != nil {
		queueLen = s.bot.QueueLen()
	}
	writeData(w, http.StatusOK, map[string]any{
		"generated_at": now,
		"today": map[string]any{
			"orders": today.Orders, "revenue_cents": today.RevenueCents,
			"revenue_brl":   domain.FormatBRL(today.RevenueCents),
			"new_customers": today.NewCustomers, "messages_in": today.MessagesIn,
			"messages_out": today.MessagesOut, "pending_review": today.PendingReview,
			"human_chats": today.HumanChats, "expired_orders": today.Expired,
			"guard_blocked": today.GuardBlocked,
		},
		"week": map[string]any{
			"orders": week.Orders, "revenue_cents": week.RevenueCents,
			"revenue_brl":   domain.FormatBRL(week.RevenueCents),
			"new_customers": week.NewCustomers,
		},
		"month": map[string]any{
			"orders": month.Orders, "revenue_cents": month.RevenueCents,
			"revenue_brl":   domain.FormatBRL(month.RevenueCents),
			"new_customers": month.NewCustomers,
		},
		"customers_total":    customers,
		"open_orders":        openOrders,
		"queue_len":          queueLen,
		"orders_by_status":   toStatusCounts(orderCounts, true),
		"payments_by_status": toStatusCounts(paymentCounts, false),
	})
}

func (s *Server) handleMetricsDaily(w http.ResponseWriter, r *http.Request) {
	from, to, _, ok := s.dayRange(w, r)
	if !ok {
		return
	}
	revenue, err := s.st.DailyRevenue(r.Context(), from, to)
	if err != nil {
		s.fail(w, err)
		return
	}
	orders, err := s.st.DailyOrders(r.Context(), from, to, "")
	if err != nil {
		s.fail(w, err)
		return
	}
	customers, err := s.st.DailyCustomers(r.Context(), from, to)
	if err != nil {
		s.fail(w, err)
		return
	}
	messagesIn, err := s.st.DailyMessages(r.Context(), from, to, "in")
	if err != nil {
		s.fail(w, err)
		return
	}
	messagesOut, err := s.st.DailyMessages(r.Context(), from, to, "out")
	if err != nil {
		s.fail(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"from":          from.UTC(),
		"to":            to.UTC(),
		"revenue":       toDailyPoints(revenue),
		"orders":        toDailyPoints(orders),
		"new_customers": toDailyPoints(customers),
		"messages_in":   toDailyPoints(messagesIn),
		"messages_out":  toDailyPoints(messagesOut),
	})
}

func (s *Server) handleMetricsAttendance(w http.ResponseWriter, r *http.Request) {
	from, to, days, ok := s.dayRange(w, r)
	if !ok {
		return
	}
	conversations, err := s.st.ConversationModeCounts(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	authors, err := s.st.MessageAuthorCounts(r.Context(), from, to)
	if err != nil {
		s.fail(w, err)
		return
	}
	botDaily, err := s.st.DailyMessagesByAuthor(r.Context(), from, to, "bot")
	if err != nil {
		s.fail(w, err)
		return
	}
	humanDaily, err := s.st.DailyMessagesByAuthor(r.Context(), from, to, "human")
	if err != nil {
		s.fail(w, err)
		return
	}
	guardDaily, err := s.st.DailyAuditAction(r.Context(), from, to, "bot.guard_rejected")
	if err != nil {
		s.fail(w, err)
		return
	}
	var guardBlocked int64
	for _, p := range guardDaily {
		guardBlocked += p.Value
	}
	writeData(w, http.StatusOK, map[string]any{
		"from": from.UTC(),
		"to":   to.UTC(),
		"days": days,
		"conversations": map[string]any{
			"total": conversations.Total, "ai": conversations.AI,
			"human": conversations.Human, "unread": conversations.Unread,
		},
		"authors":       authors,
		"guard_blocked": guardBlocked,
		"daily": map[string]any{
			"bot":           toDailyPoints(botDaily),
			"human":         toDailyPoints(humanDaily),
			"guard_blocked": toDailyPoints(guardDaily),
		},
	})
}

func (s *Server) handleMetricsTopItems(w http.ResponseWriter, r *http.Request) {
	days := queryInt(r, "days", 30)
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	rows, err := s.st.TopItems(r.Context(), since, queryInt(r, "limit", 10))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"item_id": row.ItemID, "name": row.Name, "qty": row.Qty,
			"revenue_cents": row.RevenueCents, "revenue_brl": domain.FormatBRL(row.RevenueCents),
		})
	}
	writeData(w, http.StatusOK, map[string]any{"since": since, "items": out})
}

func (s *Server) handleMetricsLLM(w http.ResponseWriter, r *http.Request) {
	days := queryInt(r, "days", 14)
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	start := time.Now().UTC().In(s.cfg.Location).AddDate(0, 0, -(days - 1))
	sinceDay := start.Format("2006-01-02")
	usage, err := s.st.ListUsageDays(r.Context(), sinceDay)
	if err != nil {
		s.fail(w, err)
		return
	}
	today := time.Now().UTC().In(s.cfg.Location).Format("2006-01-02")
	byTier, err := s.st.UsageTodayByTier(r.Context(), today)
	if err != nil {
		s.fail(w, err)
		return
	}
	budget, err := s.st.BudgetSnapshot(r.Context(), today)
	if err != nil {
		s.fail(w, err)
		return
	}
	provider, model := s.cfg.LLM.Provider, s.cfg.LLM.Model
	if s.llmConfig != nil {
		current := s.llmConfig.Status()
		provider, model = current.Provider, current.Model
	}
	providers := map[string]any{"provider": provider, "model": model, "offline": provider == "offline"}
	writeData(w, http.StatusOK, map[string]any{
		"today": today,
		"budget": map[string]any{
			"day": budget.Day, "spent_cents": budget.SpentMicros / 10000,
			"spent_brl":       domain.FormatBRL(budget.SpentMicros / 10000),
			"new_spent_cents": budget.NewSpentMicros / 10000,
			"new_spent_brl":   domain.FormatBRL(budget.NewSpentMicros / 10000),
			"cap_cents":       s.cfg.LLM.DailyBudgetCents,
			"cap_brl":         domain.FormatBRL(s.cfg.LLM.DailyBudgetCents),
		},
		"days":    usage,
		"by_tier": byTier,
		"config":  providers,
	})
}
