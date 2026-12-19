package users

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"SuperStub/internal/directory"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type invitationStore interface {
	Organisation(context.Context, string) (models.Organisation, error)
	InviteMember(context.Context, int, string, string, models.InvitationAccess, [32]byte) (models.Invitation, error)
	PendingInvitations(context.Context, string, int, int) ([]models.Invitation, int, error)
	CancelInvitation(context.Context, string) error
	AcceptInvitation(context.Context, [32]byte, string, string) (models.User, error)
}

func RegisterInvitations(router *mux.Router, store invitationStore) {
	mailer, err := invitationMailConfig(os.Getenv)
	svc := invitationService{store: store, mailConfigError: err}
	if mailer != nil {
		svc.send = mailer.send
	}
	if err != nil {
		slog.Warn("invitation creation disabled due to invalid SMTP configuration")
	}
	const base = "/api/v1/organisations/{organisation_id}/invitations"
	manage := utils.AuthMiddleware(utils.AdminOnly(http.HandlerFunc(svc.manage)))
	router.Handle(base, manage).Methods("GET", "POST", "OPTIONS")
	router.Handle(base+"/{invitation_id}", manage).Methods("DELETE", "OPTIONS")
	router.HandleFunc("/api/v1/invitations/accept", svc.accept).Methods("POST", "OPTIONS")
}

type invitationService struct {
	store           invitationStore
	send            func(context.Context, models.Invitation, string) error
	mailConfigError error
}

func invitationRequest(w http.ResponseWriter, r *http.Request, data any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	return d.Decode(data) == nil && d.Decode(new(any)) == io.EOF
}

func (s invitationService) manage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	vars := mux.Vars(r)
	_, err := s.store.Organisation(r.Context(), vars["organisation_id"])
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "organisation unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.Method {
	case http.MethodGet:
		p, err := directory.Paginated(r.URL)
		if err != nil {
			http.Error(w, "invalid pagination", 400)
			return
		}
		items, total, err := s.store.PendingInvitations(r.Context(), p.Filter, p.Limit, p.Offset())
		if err != nil {
			http.Error(w, "invitations unavailable", 503)
			return
		}
		_ = json.NewEncoder(w).Encode(directory.Result(p, "invitations", items, total))
	case http.MethodDelete:
		err := s.store.CancelInvitation(r.Context(), vars["invitation_id"])
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "could not revoke invitation", 503)
			return
		}
		w.WriteHeader(204)
	case http.MethodPost:
		var body struct {
			Invitation struct {
				models.InvitationAccess
				Recipient string `json:"recipientEmailAddress"`
				Role      string `json:"role"`
			} `json:"invitation"`
		}
		if !invitationRequest(w, r, &body) {
			http.Error(w, "invalid invitation", 400)
			return
		}
		address := strings.TrimSpace(body.Invitation.Recipient)
		role := body.Invitation.Role
		if role == "" {
			role = "organisation_member"
		}
		if !body.Invitation.InvitationAccess.Valid() || !validContactAddress(address) || (role != "organisation_member" && role != "organisation_admin") {
			http.Error(w, "invalid email, role or resource access", 400)
			return
		}
		if s.mailConfigError != nil {
			http.Error(w, "invitation mail is not configured correctly", http.StatusServiceUnavailable)
			return
		}
		var key [32]byte
		if _, err = rand.Read(key[:]); err != nil {
			http.Error(w, "could not create invitation", 503)
			return
		}
		token := base64.RawURLEncoding.EncodeToString(key[:])
		user, _ := utils.PrincipalFromContext(r.Context())
		inv, err := s.store.InviteMember(r.Context(), user.UserID, address, role, body.Invitation.InvitationAccess, sha256.Sum256(key[:]))
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "team or project not found", 404)
			return
		}
		if errors.Is(err, storage.ErrNotWorkspaceAdmin) {
			http.Error(w, err.Error(), 403)
			return
		}
		if errors.Is(err, storage.ErrConflict) {
			http.Error(w, "invitation already pending", 409)
			return
		}
		if err != nil {
			http.Error(w, "could not create invitation", 503)
			return
		}
		response := map[string]any{"invitation": inv}
		if s.send == nil {
			response["invitationToken"] = token
		} else {
			if err := s.send(r.Context(), inv, token); err != nil {
				// A client disconnect must not leave a failed invitation blocking retries.
				ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
				defer cancel()
				if revoke := s.store.CancelInvitation(ctx, inv.ID); revoke != nil && !errors.Is(revoke, sql.ErrNoRows) {
					slog.Warn("could not revoke invitation after delivery failure", "id", inv.ID)
					http.Error(w, "delivery failed, check pending invitations before retrying", http.StatusServiceUnavailable)
					return
				}
				http.Error(w, "invitation delivery failed", http.StatusBadGateway)
				return
			}
			response["delivery"] = "email"
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(response)
	}
}

func (s invitationService) accept(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	var body struct {
		Token    string `json:"invitationToken"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !invitationRequest(w, r, &body) {
		http.Error(w, "invalid registration", 400)
		return
	}
	name := strings.TrimSpace(body.Username)
	if !validNewCredentials(name, body.Password) {
		http.Error(w, "invalid username or password length", 400)
		return
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(body.Token)
	if err != nil || len(key) != 32 || len(body.Token) != 43 {
		http.Error(w, "invitation expired or unavailable", 410)
		return
	}
	user, err := s.store.AcceptInvitation(r.Context(), sha256.Sum256(key), name, body.Password)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "invitation expired or unavailable", 410)
		return
	}
	if errors.Is(err, storage.ErrConflict) {
		http.Error(w, "username already exists", 409)
		return
	}
	if err != nil {
		http.Error(w, "could not register account", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(201)
	_ = json.NewEncoder(w).Encode(user)
}
