package adminapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"deliverybot/internal/domain"
)

func TestMetricsAttendance(t *testing.T) {
	env := newTestAPI(t)
	ctx := context.Background()
	now := time.Now().UTC()

	first, err := env.st.GetOrCreateCustomer(ctx, "5511999990001@s.whatsapp.net", "5511999990001", "Ana", now)
	if err != nil {
		t.Fatalf("GetOrCreateCustomer: %v", err)
	}
	second, err := env.st.GetOrCreateCustomer(ctx, "5511999990002@s.whatsapp.net", "5511999990002", "Bruno", now)
	if err != nil {
		t.Fatalf("GetOrCreateCustomer: %v", err)
	}
	aiConv, err := env.st.GetOrCreateConversation(ctx, first.ID, now)
	if err != nil {
		t.Fatalf("GetOrCreateConversation: %v", err)
	}
	humanConv, err := env.st.GetOrCreateConversation(ctx, second.ID, now)
	if err != nil {
		t.Fatalf("GetOrCreateConversation: %v", err)
	}
	if err := env.st.SetConversationMode(ctx, humanConv.ID, domain.ModeHuman, now); err != nil {
		t.Fatalf("SetConversationMode: %v", err)
	}

	messages := []struct {
		conversationID int64
		direction      string
		author         string
	}{
		{aiConv.ID, "in", "customer"},
		{aiConv.ID, "out", "bot"},
		{aiConv.ID, "out", "bot"},
		{humanConv.ID, "in", "customer"},
		{humanConv.ID, "out", "human"},
	}
	for i, m := range messages {
		if _, err := env.st.AddMessage(ctx, m.conversationID, "wa-"+string(rune('a'+i)), m.direction, m.author, "oi", "", now); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}

	for i := 0; i < 3; i++ {
		at := now
		if i == 2 {
			at = now.AddDate(0, 0, -60)
		}
		if err := env.st.InsertAudit(ctx, domain.AuditEntry{
			ActorType: domain.ActorBot, ActorLabel: "test", Action: "bot.guard_rejected",
			EntityType: "conversation", EntityID: int64(i + 1), CreatedAt: at,
		}); err != nil {
			t.Fatalf("InsertAudit: %v", err)
		}
	}

	var out struct {
		Data struct {
			Days          int `json:"days"`
			Conversations struct {
				Total  int64 `json:"total"`
				AI     int64 `json:"ai"`
				Human  int64 `json:"human"`
				Unread int64 `json:"unread"`
			} `json:"conversations"`
			Authors      map[string]int64 `json:"authors"`
			GuardBlocked int64            `json:"guard_blocked"`
			Daily        struct {
				Bot          []dailyPointDTO `json:"bot"`
				Human        []dailyPointDTO `json:"human"`
				GuardBlocked []dailyPointDTO `json:"guard_blocked"`
			} `json:"daily"`
		} `json:"data"`
	}
	env.admin.mustJSON("GET", "/api/metrics/attendance?days=30", nil, "", "", http.StatusOK, &out)

	data := out.Data
	if data.Days != 30 {
		t.Fatalf("days = %d, quer 30", data.Days)
	}
	if data.Conversations.Total != 2 || data.Conversations.AI != 1 || data.Conversations.Human != 1 {
		t.Fatalf("conversas = %+v", data.Conversations)
	}
	wantAuthors := map[string]int64{"customer": 2, "bot": 2, "human": 1}
	for author, want := range wantAuthors {
		if data.Authors[author] != want {
			t.Fatalf("autor %s = %d, quer %d", author, data.Authors[author], want)
		}
	}
	if data.GuardBlocked != 2 {
		t.Fatalf("guard_blocked = %d, quer 2 (o evento antigo fica fora do período)", data.GuardBlocked)
	}
	if len(data.Daily.Bot) != 1 || data.Daily.Bot[0].Value != 2 {
		t.Fatalf("série do bot = %+v", data.Daily.Bot)
	}
	if len(data.Daily.Human) != 1 || data.Daily.Human[0].Value != 1 {
		t.Fatalf("série humana = %+v", data.Daily.Human)
	}
	if len(data.Daily.GuardBlocked) != 1 || data.Daily.GuardBlocked[0].Value != 2 {
		t.Fatalf("série do guardião = %+v", data.Daily.GuardBlocked)
	}
}
