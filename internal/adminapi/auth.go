package adminapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"deliverybot/internal/auth"
	"deliverybot/internal/domain"
)

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginResponse struct {
	User       userDTO    `json:"user"`
	CSRFToken  string     `json:"csrf_token"`
	ExpiresAt  time.Time  `json:"expires_at"`
	StepUpTill *time.Time `json:"step_up_until,omitempty"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.validOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_denied", "origem da requisição não permitida", nil)
		return
	}
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	email := auth.NormalizeEmail(req.Email)
	if err := auth.ValidateEmail(email); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_email", "informe um e-mail válido", nil)
		return
	}
	if req.Password == "" || len(req.Password) > 128 {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "e-mail ou senha inválidos", nil)
		return
	}
	now := time.Now().UTC()
	ip := s.clientIP(r)
	since := now.Add(-s.cfg.Admin.LoginWindow)
	byIdent, byIP, err := s.st.CountRecentLoginFailures(r.Context(), email, ip, since)
	if err != nil {
		s.fail(w, err)
		return
	}
	if byIdent >= s.cfg.Admin.LoginMaxAttempts || byIP >= s.cfg.Admin.LoginMaxAttempts*5 {
		w.Header().Set("Retry-After", "900")
		writeError(w, http.StatusTooManyRequests, "login_locked", "muitas tentativas; aguarde antes de tentar novamente", nil)
		return
	}

	user, err := s.st.GetUserByEmail(r.Context(), email)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			s.fail(w, err)
			return
		}
		auth.BurnPasswordTime(req.Password)
		_ = s.st.RecordLoginAttempt(r.Context(), email, ip, false, now)
		s.audit(r, nil, "auth.login_failed", "user", 0, nil, map[string]any{"email": email, "reason": "unknown_user"})
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "e-mail ou senha inválidos", nil)
		return
	}
	ok, err := auth.VerifyPassword(user.PasswordHash, req.Password)
	if err != nil {
		s.log.Error("hash de senha inválido no banco", "user_id", user.ID, "err", err)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "e-mail ou senha inválidos", nil)
		return
	}
	if !ok || !user.Active {
		_ = s.st.RecordLoginAttempt(r.Context(), email, ip, false, now)
		s.audit(r, nil, "auth.login_failed", "user", user.ID, nil, map[string]any{"email": email, "reason": "bad_password_or_inactive"})
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "e-mail ou senha inválidos", nil)
		return
	}

	token, err := auth.NewToken(32)
	if err != nil {
		s.fail(w, err)
		return
	}
	csrf, err := auth.NewToken(24)
	if err != nil {
		s.fail(w, err)
		return
	}
	expires := now.Add(s.cfg.Admin.SessionTTL)
	if err := s.st.CreateSession(r.Context(), auth.TokenHash(token), csrf, user.ID, expires, ip, truncateUA(r.UserAgent()), now); err != nil {
		s.fail(w, err)
		return
	}
	_ = s.st.RecordLoginAttempt(r.Context(), email, ip, true, now)
	setSessionCookie(w, s.cfg, token)
	s.audit(r, nil, "auth.login", "user", user.ID, nil, map[string]any{"email": email, "ip": ip})
	writeData(w, http.StatusOK, loginResponse{User: toUserDTO(user), CSRFToken: csrf, ExpiresAt: expires.UTC()})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p == nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
		return
	}
	if err := s.st.DeleteSession(r.Context(), p.Session.TokenHash); err != nil {
		s.fail(w, err)
		return
	}
	clearCookie(w, s.cfg)
	s.audit(r, p, "auth.logout", "user", p.User.ID, nil, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p == nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
		return
	}
	step := nullableTime(p.Session.StepUpUntil)
	writeData(w, http.StatusOK, map[string]any{
		"user":          toUserDTO(p.User),
		"csrf_token":    p.Session.CSRFToken,
		"expires_at":    p.Session.ExpiresAt.UTC(),
		"step_up_until": step,
		"permissions":   permissionsFor(p.User.Role),
	})
}

type stepUpRequest struct {
	Password string `json:"password"`
}

func (s *Server) handleStepUp(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p == nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
		return
	}
	var req stepUpRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	now := time.Now().UTC()
	ip := s.clientIP(r)
	identifier := "stepup:" + p.User.Email
	since := now.Add(-s.cfg.Admin.LoginWindow)
	byIdent, byIP, err := s.st.CountRecentLoginFailures(r.Context(), identifier, ip, since)
	if err != nil {
		s.fail(w, err)
		return
	}
	if byIdent >= s.cfg.Admin.LoginMaxAttempts || byIP >= s.cfg.Admin.LoginMaxAttempts*5 {
		w.Header().Set("Retry-After", "900")
		writeError(w, http.StatusTooManyRequests, "login_locked", "muitas tentativas; aguarde antes de tentar novamente", nil)
		return
	}
	ok, err := auth.VerifyPassword(p.User.PasswordHash, req.Password)
	if err != nil || !ok {
		_ = s.st.RecordLoginAttempt(r.Context(), identifier, ip, false, now)
		auth.BurnPasswordTime(req.Password)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "senha inválida", nil)
		return
	}
	_ = s.st.RecordLoginAttempt(r.Context(), identifier, ip, true, now)
	until := now.Add(s.cfg.Admin.StepUpTTL)
	if err := s.st.SetStepUp(r.Context(), p.Session.TokenHash, until); err != nil {
		s.fail(w, err)
		return
	}
	p.Session.StepUpUntil = until
	s.audit(r, p, "auth.step_up", "user", p.User.ID, nil, map[string]any{"until": until})
	writeData(w, http.StatusOK, map[string]any{"step_up_until": until})
}

type passwordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p == nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "autenticação necessária", nil)
		return
	}
	var req passwordRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	ok, err := auth.VerifyPassword(p.User.PasswordHash, req.CurrentPassword)
	if err != nil || !ok {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "senha atual inválida", nil)
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_password", err.Error(), map[string]any{"field": "new_password"})
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		s.fail(w, err)
		return
	}
	now := time.Now().UTC()
	updated, err := s.st.UpdateUser(r.Context(), p.User.ID, p.User.Name, p.User.Role, true, &hash, p.User.Version, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	_ = s.st.DeleteUserSessions(r.Context(), p.User.ID, p.Session.TokenHash)
	s.audit(r, p, "auth.password_change", "user", p.User.ID, nil, nil)
	writeData(w, http.StatusOK, map[string]any{"user": toUserDTO(updated)})
}

func permissionsFor(role domain.Role) []string {
	if role == domain.RoleAdmin {
		return []string{"read", "orders", "payments", "conversations", "catalog", "settings", "users", "audit", "step_up"}
	}
	return []string{"read", "orders", "payments", "conversations"}
}

func truncateUA(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		return s[:300]
	}
	return s
}

func (s *Server) audit(r *http.Request, p *principal, action, entityType string, entityID int64, before, after any) {
	entry := domain.AuditEntry{
		ActorType: domain.ActorSystem, ActorLabel: "admin_api",
		Action: action, EntityType: entityType, EntityID: entityID,
		BeforeJSON: rawJSONString(before), AfterJSON: rawJSONString(after),
		IP: s.clientIP(r), UserAgent: truncateUA(r.UserAgent()), CreatedAt: time.Now().UTC(),
	}
	if p != nil && p.User != nil {
		entry.ActorType = domain.ActorHuman
		entry.ActorID = p.User.ID
		entry.ActorLabel = p.User.Email
	}
	if err := s.st.InsertAudit(r.Context(), entry); err != nil {
		s.log.Warn("gravar auditoria", "err", err, "action", action)
	}
}
