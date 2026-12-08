package adminapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"deliverybot/internal/auth"
	"deliverybot/internal/domain"
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListUsers(r.Context(), queryBool(r, "include_inactive", false))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]userDTO, 0, len(rows))
	for i := range rows {
		out = append(out, toUserDTO(&rows[i]))
	}
	writeData(w, http.StatusOK, out)
}

type createUserRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	email := auth.NormalizeEmail(req.Email)
	if err := auth.ValidateEmail(email); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_email", "informe um e-mail válido", map[string]any{"field": "email"})
		return
	}
	name := domain.CleanLine(req.Name, 120)
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_password", err.Error(), map[string]any{"field": "password"})
		return
	}
	role := domain.Role(strings.TrimSpace(req.Role))
	if role == "" {
		role = domain.RoleOperator
	}
	if role != domain.RoleAdmin && role != domain.RoleOperator {
		writeError(w, http.StatusUnprocessableEntity, "invalid_role", "papel deve ser operator ou admin", nil)
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.fail(w, err)
		return
	}
	user, err := s.st.CreateUser(r.Context(), email, name, hash, role, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	p := principalFrom(r)
	s.audit(r, p, "user.create", "user", user.ID, nil, map[string]any{"email": user.Email, "role": string(user.Role)})
	etag(w, user.Version)
	writeData(w, http.StatusCreated, toUserDTO(user))
}

type updateUserRequest struct {
	Name            string `json:"name"`
	Role            string `json:"role"`
	Active          *bool  `json:"active"`
	NewPassword     string `json:"new_password"`
	ExpectedVersion int64  `json:"expected_version"`
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	var req updateUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.st.GetUserByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	p := principalFrom(r)
	version := req.ExpectedVersion
	if version <= 0 {
		version = current.Version
	}
	if !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o usuário foi alterado; recarregue", nil)
		return
	}
	name := current.Name
	if strings.TrimSpace(req.Name) != "" {
		name = domain.CleanLine(req.Name, 120)
		if name == "" {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "nome inválido", map[string]any{"field": "name"})
			return
		}
	}
	role := current.Role
	if strings.TrimSpace(req.Role) != "" {
		role = domain.Role(strings.TrimSpace(req.Role))
		if role != domain.RoleAdmin && role != domain.RoleOperator {
			writeError(w, http.StatusUnprocessableEntity, "invalid_role", "papel deve ser operator ou admin", nil)
			return
		}
	}
	active := current.Active
	if req.Active != nil {
		active = *req.Active
	}
	if id == p.User.ID && (!active || role != domain.RoleAdmin) {
		writeError(w, http.StatusConflict, "self_lockout", "não é possível remover seu próprio acesso de administrador", nil)
		return
	}
	if !active || role != domain.RoleAdmin {
		if current.Role == domain.RoleAdmin && current.Active {
			admins, err := s.st.CountActiveAdmins(r.Context())
			if err != nil {
				s.fail(w, err)
				return
			}
			if admins <= 1 {
				writeError(w, http.StatusConflict, "last_admin", "deve existir ao menos um administrador ativo", nil)
				return
			}
		}
	}
	var hashPtr *string
	if strings.TrimSpace(req.NewPassword) != "" {
		if err := auth.ValidatePassword(req.NewPassword); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_password", err.Error(), map[string]any{"field": "new_password"})
			return
		}
		hash, err := auth.HashPassword(req.NewPassword)
		if err != nil {
			s.fail(w, err)
			return
		}
		hashPtr = &hash
	}
	updated, err := s.st.UpdateUser(r.Context(), id, name, role, active, hashPtr, version, time.Now().UTC())
	if err != nil {
		s.fail(w, err)
		return
	}
	if (!active || hashPtr != nil) && id != p.User.ID {
		_ = s.st.DeleteUserSessions(r.Context(), id, "")
	}
	s.audit(r, p, "user.update", "user", id, toUserDTO(current), toUserDTO(updated))
	etag(w, updated.Version)
	writeData(w, http.StatusOK, toUserDTO(updated))
}

func (s *Server) handleDeactivateUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.fail(w, err)
		return
	}
	p := principalFrom(r)
	if id == p.User.ID {
		writeError(w, http.StatusConflict, "self_lockout", "não é possível desativar seu próprio usuário", nil)
		return
	}
	current, err := s.st.GetUserByID(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	version := queryInt64(r, "version", current.Version)
	if version > 0 && !ifMatchOK(r, version) {
		writeError(w, http.StatusPreconditionFailed, "version_conflict", "o usuário foi alterado; recarregue", nil)
		return
	}
	if current.Role == domain.RoleAdmin && current.Active {
		admins, err := s.st.CountActiveAdmins(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		if admins <= 1 {
			writeError(w, http.StatusConflict, "last_admin", "deve existir ao menos um administrador ativo", nil)
			return
		}
	}
	if err := s.st.DeactivateUser(r.Context(), id, time.Now().UTC()); err != nil {
		if errors.Is(err, domain.ErrNotFound) && !current.Active {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.fail(w, err)
		return
	}
	_ = s.st.DeleteUserSessions(r.Context(), id, "")
	s.audit(r, p, "user.deactivate", "user", id, toUserDTO(current), map[string]any{"active": false})
	w.WriteHeader(http.StatusNoContent)
}
