package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"selfcloud/internal/audit"
	"selfcloud/internal/domain"
	"selfcloud/internal/middleware"
	"selfcloud/internal/pathutil"
	"selfcloud/internal/repository"
	"selfcloud/internal/storage"
)

var errShareNodeNotFound = errors.New("node not found")

type SharesHandler struct {
	transactor repository.Transactor
	shareRepo  repository.ShareRepository
	nodeRepo   repository.NodeRepository
	userRepo   repository.UserRepository
	storage    storage.Storage
	logger     *slog.Logger
}

func NewSharesHandler(transactor repository.Transactor, shareRepo repository.ShareRepository, nodeRepo repository.NodeRepository, userRepo repository.UserRepository, blobStore storage.Storage, logger *slog.Logger) *SharesHandler {
	return &SharesHandler{
		transactor: transactor,
		shareRepo:  shareRepo,
		nodeRepo:   nodeRepo,
		userRepo:   userRepo,
		storage:    blobStore,
		logger:     logger,
	}
}

type CreateShareRequest struct {
	Path           string     `json:"path"`
	IncludeSubdirs bool       `json:"include_subdirs"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
}

type ShareResponse struct {
	ID             int64      `json:"id"`
	Token          string     `json:"token"`
	Path           string     `json:"path"`
	IsDir          bool       `json:"is_dir"`
	IncludeSubdirs bool       `json:"include_subdirs"`
	ShareURL       string     `json:"share_url"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// CreateShareHandler creates a new public link share for a file or directory.
func (h *SharesHandler) CreateShareHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	user := middleware.UserFromContext(r.Context())
	if user == nil {
		writeJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req CreateShareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON payload: missing 'path'")
		return
	}

	cleanPath := pathutil.NormalizePath(req.Path)
	if cleanPath == "" || cleanPath == "/" {
		writeJSONError(w, http.StatusBadRequest, "Cannot share root directory")
		return
	}
	if err := pathutil.ValidatePathLength(cleanPath); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	share, isNew, err := h.createOrGetShare(r.Context(), user.ID, cleanPath, req.IncludeSubdirs, req.ExpiresAt)
	if err != nil {
		if errors.Is(err, errShareNodeNotFound) {
			writeJSONError(w, http.StatusNotFound, "File or directory not found")
			return
		}
		h.logger.Error("Failed to create share", slog.Any("error", err))
		writeJSONError(w, http.StatusInternalServerError, "Failed to create public share")
		return
	}

	if isNew {
		audit.Record(r.Context(), "api_create_share", cleanPath, fmt.Sprintf("User %q created public share link for %q", user.Username, cleanPath))
		writeJSON(w, http.StatusCreated, map[string]any{
			"share": formatShareResponse(r, share),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"share": formatShareResponse(r, share),
	})
}

func (h *SharesHandler) createOrGetShare(ctx context.Context, userID int64, cleanPath string, reqIncludeSubdirs bool, expiresAt *time.Time) (*domain.Share, bool, error) {
	var share *domain.Share
	isNew := false

	err := h.transactor.WithTx(ctx, func(tx *repository.Repositories) error {
		node, err := tx.Nodes.GetByPath(ctx, userID, cleanPath)
		if err != nil {
			return err
		}
		if node == nil {
			return errShareNodeNotFound
		}

		existing, err := tx.Shares.GetByPath(ctx, userID, cleanPath)
		if err != nil {
			return err
		}
		if existing != nil {
			if !existing.IsExpired() {
				share = existing
				return nil
			}
			if err := tx.Shares.DeleteByToken(ctx, existing.Token, userID); err != nil {
				return fmt.Errorf("failed to remove expired share in tx: %w", err)
			}
		}

		share = &domain.Share{
			Token:          generateShareToken(),
			UserID:         userID,
			Path:           cleanPath,
			IsDir:          node.IsDir,
			IncludeSubdirs: node.IsDir && reqIncludeSubdirs,
			ExpiresAt:      expiresAt,
			CreatedAt:      time.Now(),
		}
		if err := tx.Shares.Create(ctx, share); err != nil {
			return fmt.Errorf("failed to create share in tx: %w", err)
		}
		isNew = true
		return nil
	})
	return share, isNew, err
}

// ListSharesHandler returns all active shares created by the authenticated user.
func (h *SharesHandler) ListSharesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	user := middleware.UserFromContext(r.Context())
	if user == nil {
		writeJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	shares, err := h.shareRepo.ListByUserID(r.Context(), user.ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Failed to fetch user shares")
		return
	}

	res := make([]ShareResponse, 0, len(shares))
	for _, s := range shares {
		res = append(res, formatShareResponse(r, s))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"shares": res,
	})
}

// RevokeShareHandler deletes/revokes a public share link by token.
func (h *SharesHandler) RevokeShareHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	user := middleware.UserFromContext(r.Context())
	if user == nil {
		writeJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	token := r.URL.Query().Get("token")
	if token == "" {
		var body struct {
			Token string `json:"token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		token = body.Token
	}

	if token == "" {
		writeJSONError(w, http.StatusBadRequest, "Missing 'token' query parameter or body payload")
		return
	}

	if err := h.shareRepo.DeleteByToken(r.Context(), token, user.ID); err != nil {
		writeJSONError(w, http.StatusNotFound, "Share not found or access denied")
		return
	}

	audit.Record(r.Context(), "api_revoke_share", token, fmt.Sprintf("User %q revoked public share %q", user.Username, token))
	writeStatusOK(w)
}

func formatShareResponse(r *http.Request, s *domain.Share) ShareResponse {
	shareURL := fmt.Sprintf("%s/s/%s", resolveBaseURL(r), s.Token)

	return ShareResponse{
		ID:             s.ID,
		Token:          s.Token,
		Path:           s.Path,
		IsDir:          s.IsDir,
		IncludeSubdirs: s.IncludeSubdirs,
		ShareURL:       shareURL,
		ExpiresAt:      s.ExpiresAt,
		CreatedAt:      s.CreatedAt,
	}
}

func generateShareToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("s_%s", hex.EncodeToString(b))
}
