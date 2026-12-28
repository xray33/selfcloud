package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"selfcloud/internal/domain"
	"selfcloud/internal/middleware"
	"selfcloud/internal/pathutil"
	"selfcloud/internal/repository"
	"selfcloud/internal/storage"
)

type mockTransactor struct {
	repos *repository.Repositories
}

func (m *mockTransactor) WithTx(ctx context.Context, fn func(txRepo *repository.Repositories) error) error {
	return fn(m.repos)
}

type mockNodeRepo struct {
	nodes           map[string]*domain.Node
	deleteErr       error
	deletePrefixErr error
	movePrefixErr   error
}

func (m *mockNodeRepo) GetByPath(ctx context.Context, userID int64, path string) (*domain.Node, error) {
	return m.nodes[pathutil.NormalizePath(path)], nil
}
func (m *mockNodeRepo) ListByParentPath(ctx context.Context, userID int64, parentPath string) ([]*domain.Node, error) {
	norm := pathutil.NormalizePath(parentPath)
	var out []*domain.Node
	for _, n := range m.nodes {
		if n.UserID == userID && pathutil.NormalizePath(n.ParentPath) == norm {
			out = append(out, n)
		}
	}
	return out, nil
}
func (m *mockNodeRepo) Create(ctx context.Context, node *domain.Node) error {
	m.nodes[pathutil.NormalizePath(node.Path)] = node
	return nil
}
func (m *mockNodeRepo) Update(ctx context.Context, node *domain.Node) error {
	m.nodes[pathutil.NormalizePath(node.Path)] = node
	return nil
}
func (m *mockNodeRepo) Delete(ctx context.Context, userID int64, path string) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.nodes, pathutil.NormalizePath(path))
	return nil
}
func (m *mockNodeRepo) DeletePrefix(ctx context.Context, userID int64, pathPrefix string) error {
	if m.deletePrefixErr != nil {
		return m.deletePrefixErr
	}
	norm := pathutil.NormalizePath(pathPrefix)
	for p := range m.nodes {
		if p == norm || strings.HasPrefix(p, norm+"/") {
			delete(m.nodes, p)
		}
	}
	return nil
}
func (m *mockNodeRepo) MovePrefix(ctx context.Context, userID int64, oldPrefix, newPrefix string) error {
	if m.movePrefixErr != nil {
		return m.movePrefixErr
	}
	oldNorm := pathutil.NormalizePath(oldPrefix)
	newNorm := pathutil.NormalizePath(newPrefix)
	if n, ok := m.nodes[oldNorm]; ok {
		delete(m.nodes, oldNorm)
		n.Path = newNorm
		m.nodes[newNorm] = n
	}
	return nil
}
func (m *mockNodeRepo) EnsureParentDirectoryExists(ctx context.Context, userID int64, parentPath string) error {
	return nil
}
func (m *mockNodeRepo) TouchAncestors(ctx context.Context, userID int64, paths ...string) error {
	return nil
}
func (m *mockNodeRepo) RecalculateDirectorySizes(ctx context.Context, userID int64) error {
	return nil
}

type mockShareRepo struct {
	shares map[string]*domain.Share
}

func (m *mockShareRepo) Create(ctx context.Context, share *domain.Share) error {
	share.Path = pathutil.NormalizePath(share.Path)
	m.shares[share.Path] = share
	return nil
}
func (m *mockShareRepo) GetByToken(ctx context.Context, token string) (*domain.Share, error) {
	for _, s := range m.shares {
		if s.Token == token {
			return s, nil
		}
	}
	return nil, nil
}
func (m *mockShareRepo) GetByPath(ctx context.Context, userID int64, path string) (*domain.Share, error) {
	s := m.shares[pathutil.NormalizePath(path)]
	if s != nil && s.UserID == userID {
		return s, nil
	}
	return nil, nil
}
func (m *mockShareRepo) ListByUserID(ctx context.Context, userID int64) ([]*domain.Share, error) {
	var list []*domain.Share
	for _, s := range m.shares {
		if s.UserID == userID {
			list = append(list, s)
		}
	}
	return list, nil
}
func (m *mockShareRepo) DeleteByToken(ctx context.Context, token string, userID int64) error {
	for p, s := range m.shares {
		if s.Token == token && s.UserID == userID {
			delete(m.shares, p)
			return nil
		}
	}
	return fmt.Errorf("not found")
}
func (m *mockShareRepo) DeleteByPath(ctx context.Context, userID int64, path string) (int64, error) {
	norm := pathutil.NormalizePath(path)
	if s, ok := m.shares[norm]; ok && s.UserID == userID {
		delete(m.shares, norm)
		return 1, nil
	}
	return 0, nil
}
func (m *mockShareRepo) DeleteByPrefix(ctx context.Context, userID int64, pathPrefix string) (int64, error) {
	norm := pathutil.NormalizePath(pathPrefix)
	var count int64
	for p, s := range m.shares {
		if s.UserID != userID {
			continue
		}
		if norm == "/" || p == norm || strings.HasPrefix(p, norm+"/") {
			delete(m.shares, p)
			count++
		}
	}
	return count, nil
}

type mockShareUserRepo struct {
	users map[int64]*domain.User
}

func (m *mockShareUserRepo) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	for _, u := range m.users {
		if u.Username == username {
			return u, nil
		}
	}
	return nil, nil
}
func (m *mockShareUserRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	return nil, nil
}
func (m *mockShareUserRepo) GetByID(ctx context.Context, id int64) (*domain.User, error) {
	return m.users[id], nil
}
func (m *mockShareUserRepo) Create(ctx context.Context, user *domain.User) error { return nil }
func (m *mockShareUserRepo) Update(ctx context.Context, user *domain.User) error { return nil }
func (m *mockShareUserRepo) ListAll(ctx context.Context) ([]*domain.User, error) { return nil, nil }
func (m *mockShareUserRepo) Delete(ctx context.Context, username string) error   { return nil }

func TestCreateShareHandler(t *testing.T) {
	nodeRepo := &mockNodeRepo{nodes: make(map[string]*domain.Node)}
	shareRepo := &mockShareRepo{shares: make(map[string]*domain.Share)}
	repos := &repository.Repositories{
		Nodes:  nodeRepo,
		Shares: shareRepo,
	}
	tx := &mockTransactor{repos: repos}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	handler := NewSharesHandler(tx, shareRepo, nodeRepo, nil, nil, logger)

	user := &domain.User{ID: 1, Username: "alice"}

	// Seed nodes
	nodeRepo.nodes["/test.txt"] = &domain.Node{
		ID:         10,
		UserID:     1,
		Path:       "/test.txt",
		ParentPath: "/",
		Name:       "test.txt",
		IsDir:      false,
		FileID:     "00000001test",
		CreatedAt:  time.Now(),
	}
	nodeRepo.nodes["/projects"] = &domain.Node{
		ID:         11,
		UserID:     1,
		Path:       "/projects",
		ParentPath: "/",
		Name:       "projects",
		IsDir:      true,
		CreatedAt:  time.Now(),
	}
	nodeRepo.nodes["/projects/readme.md"] = &domain.Node{
		ID:         12,
		UserID:     1,
		Path:       "/projects/readme.md",
		ParentPath: "/projects",
		Name:       "readme.md",
		IsDir:      false,
		CreatedAt:  time.Now(),
	}

	t.Run("Create new share forces include_subdirs=false for files", func(t *testing.T) {
		reqBody, _ := json.Marshal(CreateShareRequest{Path: "/test.txt", IncludeSubdirs: true})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/shares", bytes.NewReader(reqBody))
		req = req.WithContext(middleware.WithUser(req.Context(), user))
		w := httptest.NewRecorder()

		handler.CreateShareHandler(w, req)

		if w.Code != http.StatusCreated {
			t.Fatalf("expected status 201 Created, got %d: %s", w.Code, w.Body.String())
		}

		var res struct {
			Share ShareResponse `json:"share"`
		}
		if err := json.NewDecoder(w.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}

		if res.Share.Path != "/test.txt" || res.Share.Token == "" || res.Share.IncludeSubdirs {
			t.Fatalf("unexpected share response: %+v", res.Share)
		}
	})

	t.Run("Create share for existing share returns 200 OK with same token", func(t *testing.T) {
		reqBody, _ := json.Marshal(CreateShareRequest{Path: "/test.txt"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/shares", bytes.NewReader(reqBody))
		req = req.WithContext(middleware.WithUser(req.Context(), user))
		w := httptest.NewRecorder()

		handler.CreateShareHandler(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200 OK for existing share, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("Create share for root directory is rejected with 400", func(t *testing.T) {
		reqBody, _ := json.Marshal(CreateShareRequest{Path: "/", IncludeSubdirs: true})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/shares", bytes.NewReader(reqBody))
		req = req.WithContext(middleware.WithUser(req.Context(), user))
		w := httptest.NewRecorder()

		handler.CreateShareHandler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400 Bad Request for root share, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("Concurrent directory and nested file shares do not conflict", func(t *testing.T) {
		// Share directory /projects with subdirectories
		dirBody, _ := json.Marshal(CreateShareRequest{Path: "/projects", IncludeSubdirs: true})
		reqDir := httptest.NewRequest(http.MethodPost, "/api/v1/shares", bytes.NewReader(dirBody))
		reqDir = reqDir.WithContext(middleware.WithUser(reqDir.Context(), user))
		wDir := httptest.NewRecorder()
		handler.CreateShareHandler(wDir, reqDir)
		if wDir.Code != http.StatusCreated {
			t.Fatalf("expected 201 for dir share, got %d: %s", wDir.Code, wDir.Body.String())
		}

		// Share nested file /projects/readme.md concurrently
		fileBody, _ := json.Marshal(CreateShareRequest{Path: "/projects/readme.md"})
		reqFile := httptest.NewRequest(http.MethodPost, "/api/v1/shares", bytes.NewReader(fileBody))
		reqFile = reqFile.WithContext(middleware.WithUser(reqFile.Context(), user))
		wFile := httptest.NewRecorder()
		handler.CreateShareHandler(wFile, reqFile)
		if wFile.Code != http.StatusCreated {
			t.Fatalf("expected 201 for nested file share, got %d: %s", wFile.Code, wFile.Body.String())
		}

		var dirRes, fileRes struct {
			Share ShareResponse `json:"share"`
		}
		_ = json.NewDecoder(wDir.Body).Decode(&dirRes)
		_ = json.NewDecoder(wFile.Body).Decode(&fileRes)
		if !dirRes.Share.IsDir || !dirRes.Share.IncludeSubdirs {
			t.Fatalf("expected recursive dir share, got %+v", dirRes.Share)
		}
		if dirRes.Share.Token == fileRes.Share.Token {
			t.Fatalf("expected distinct tokens for dir and nested file shares")
		}
	})

	t.Run("Create share for nonexistent node returns 404", func(t *testing.T) {
		reqBody, _ := json.Marshal(CreateShareRequest{Path: "/nonexistent.txt"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/shares", bytes.NewReader(reqBody))
		req = req.WithContext(middleware.WithUser(req.Context(), user))
		w := httptest.NewRecorder()

		handler.CreateShareHandler(w, req)

		if w.Code != http.StatusNotFound {
			t.Fatalf("expected status 404 Not Found, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("Expired share returns 404 in PublicShareInfoHandler and is replaced on re-share", func(t *testing.T) {
		shareRepo.shares["/expired.txt"] = &domain.Share{
			Token:     "expired_token_123",
			UserID:    user.ID,
			Path:      "/expired.txt",
			ExpiresAt: new(time.Now().Add(-1 * time.Hour)),
			CreatedAt: time.Now().Add(-2 * time.Hour),
		}
		nodeRepo.nodes["/expired.txt"] = &domain.Node{
			UserID: user.ID,
			Path:   "/expired.txt",
			Name:   "expired.txt",
		}

		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares?token=expired_token_123", nil)
		w := httptest.NewRecorder()
		handler.PublicShareInfoHandler(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for expired share, got %d", w.Code)
		}

		// Re-sharing replaces expired share with a fresh token
		reqBody, _ := json.Marshal(CreateShareRequest{Path: "/expired.txt"})
		reReq := httptest.NewRequest(http.MethodPost, "/api/v1/shares", bytes.NewReader(reqBody))
		reReq = reReq.WithContext(middleware.WithUser(reReq.Context(), user))
		reW := httptest.NewRecorder()
		handler.CreateShareHandler(reW, reReq)
		if reW.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created when replacing expired share, got %d", reW.Code)
		}
		var res struct {
			Share ShareResponse `json:"share"`
		}
		_ = json.NewDecoder(reW.Body).Decode(&res)
		if res.Share.Token == "expired_token_123" {
			t.Fatalf("expected fresh token when replacing expired share")
		}
	})
}

func TestPublicDirectoryShareHandlers(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "public_dir_share_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	st, err := storage.NewLocalStorage(tempDir)
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}

	user := &domain.User{ID: 1, Username: "alice"}
	nodeRepo := &mockNodeRepo{nodes: make(map[string]*domain.Node)}
	shareRepo := &mockShareRepo{shares: make(map[string]*domain.Share)}
	userRepo := &mockShareUserRepo{users: map[int64]*domain.User{1: user}}
	tx := &mockTransactor{repos: &repository.Repositories{Nodes: nodeRepo, Shares: shareRepo}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewSharesHandler(tx, shareRepo, nodeRepo, userRepo, st, logger)

	now := time.Now()
	seedNodes := []*domain.Node{
		{ID: 1, UserID: 1, Path: "/private", ParentPath: "/", Name: "private", IsDir: true, MTime: now},
		{ID: 2, UserID: 1, Path: "/private/secret.txt", ParentPath: "/private", Name: "secret.txt", IsDir: false, Size: 6, MTime: now},
		{ID: 3, UserID: 1, Path: "/private/shared", ParentPath: "/private", Name: "shared", IsDir: true, Size: 25, MTime: now},
		{ID: 4, UserID: 1, Path: "/private/shared/root.txt", ParentPath: "/private/shared", Name: "root.txt", IsDir: false, Size: 10, ContentType: "text/plain", ETag: "e1", MTime: now},
		{ID: 5, UserID: 1, Path: "/private/shared/sub", ParentPath: "/private/shared", Name: "sub", IsDir: true, Size: 15, MTime: now},
		{ID: 6, UserID: 1, Path: "/private/shared/sub/deep.txt", ParentPath: "/private/shared/sub", Name: "deep.txt", IsDir: false, Size: 15, ContentType: "text/plain", ETag: "e2", MTime: now},
	}
	for _, n := range seedNodes {
		nodeRepo.nodes[n.Path] = n
	}
	_, _ = st.Write(user.Username, "/private/secret.txt", bytes.NewReader([]byte("secret")))
	_, _ = st.Write(user.Username, "/private/shared/root.txt", bytes.NewReader([]byte("root-hello")))
	_, _ = st.Write(user.Username, "/private/shared/sub/deep.txt", bytes.NewReader([]byte("deep-nested-123")))

	// Non-recursive share
	shareRepo.shares["/private/shared"] = &domain.Share{
		ID:             100,
		Token:          "tok_flat",
		UserID:         1,
		Path:           "/private/shared",
		IsDir:          true,
		IncludeSubdirs: false,
		CreatedAt:      now,
	}

	t.Run("PublicShareInfo does not leak owner internal path and computes direct-files size when non-recursive", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares?token=tok_flat", nil)
		w := httptest.NewRecorder()
		handler.PublicShareInfoHandler(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
		}
		raw := w.Body.String()
		if strings.Contains(raw, "/private/shared") {
			t.Fatalf("public info leaked owner absolute path: %s", raw)
		}
		var info PublicShareInfo
		if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if info.Name != "shared" || !info.IsDir || info.IncludeSubdirs || info.Size != 10 {
			t.Fatalf("unexpected non-recursive info: %+v", info)
		}
	})

	t.Run("Non-recursive share hides subdirectories in listing and rejects subdir navigation", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/files?token=tok_flat", nil)
		w := httptest.NewRecorder()
		handler.PublicShareFilesHandler(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
		}
		var res struct {
			CurrentPath string            `json:"current_path"`
			Items       []PublicShareItem `json:"items"`
		}
		if err := json.NewDecoder(w.Body).Decode(&res); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if len(res.Items) != 1 || res.Items[0].Name != "root.txt" || res.Items[0].Path != "/root.txt" {
			t.Fatalf("expected only root.txt in non-recursive listing, got %+v", res.Items)
		}

		// Attempting to list /sub must return 403
		subReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/files?token=tok_flat&path=/sub", nil)
		subW := httptest.NewRecorder()
		handler.PublicShareFilesHandler(subW, subReq)
		if subW.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for subdir listing on non-recursive share, got %d", subW.Code)
		}
	})

	t.Run("Non-recursive share allows direct file download, blocks nested files/dirs, and zips only direct files", func(t *testing.T) {
		// Direct file download works with nosniff + attachment headers
		dlReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/download?token=tok_flat&path=/root.txt", nil)
		dlW := httptest.NewRecorder()
		handler.PublicShareDownloadHandler(dlW, dlReq)
		if dlW.Code != http.StatusOK || dlW.Body.String() != "root-hello" {
			t.Fatalf("expected direct file download 'root-hello', got %d %q", dlW.Code, dlW.Body.String())
		}
		if dlW.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("expected X-Content-Type-Options: nosniff")
		}

		// Nested file download blocked with 403
		nestedReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/download?token=tok_flat&path=/sub/deep.txt", nil)
		nestedW := httptest.NewRecorder()
		handler.PublicShareDownloadHandler(nestedW, nestedReq)
		if nestedW.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for nested file download, got %d", nestedW.Code)
		}

		// Probing hidden subdir as download returns 404
		dirProbeReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/download?token=tok_flat&path=/sub", nil)
		dirProbeW := httptest.NewRecorder()
		handler.PublicShareDownloadHandler(dirProbeW, dirProbeReq)
		if dirProbeW.Code != http.StatusNotFound {
			t.Fatalf("expected 404 when probing hidden subdir download, got %d", dirProbeW.Code)
		}

		// Root ZIP must contain root.txt ONLY (no sub/deep.txt)
		zipReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/download?token=tok_flat", nil)
		zipW := httptest.NewRecorder()
		handler.PublicShareDownloadHandler(zipW, zipReq)
		if zipW.Code != http.StatusOK {
			t.Fatalf("expected 200 for ZIP download, got %d", zipW.Code)
		}
		zr, err := zip.NewReader(bytes.NewReader(zipW.Body.Bytes()), int64(zipW.Body.Len()))
		if err != nil {
			t.Fatalf("failed reading ZIP archive: %v", err)
		}
		var names []string
		for _, f := range zr.File {
			names = append(names, f.Name)
			if strings.Contains(f.Name, "sub") || strings.Contains(f.Name, "deep.txt") {
				t.Fatalf("non-recursive ZIP leaked subdirectory entry: %s", f.Name)
			}
		}
		if !strings.Contains(strings.Join(names, ","), "shared/root.txt") {
			t.Fatalf("expected shared/root.txt in ZIP, got %v", names)
		}
	})

	// Switch to recursive share
	shareRepo.shares["/private/shared"].IncludeSubdirs = true
	shareRepo.shares["/private/shared"].Token = "tok_rec"

	t.Run("Recursive share lists subdirectories, downloads nested files, zips recursively, and blocks path traversal", func(t *testing.T) {
		// List /sub
		subReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/files?token=tok_rec&path=/sub", nil)
		subW := httptest.NewRecorder()
		handler.PublicShareFilesHandler(subW, subReq)
		if subW.Code != http.StatusOK {
			t.Fatalf("expected 200 listing /sub, got %d: %s", subW.Code, subW.Body.String())
		}
		var res struct {
			CurrentPath string            `json:"current_path"`
			Items       []PublicShareItem `json:"items"`
		}
		_ = json.NewDecoder(subW.Body).Decode(&res)
		if res.CurrentPath != "/sub" || len(res.Items) != 1 || res.Items[0].Path != "/sub/deep.txt" {
			t.Fatalf("unexpected /sub listing: %+v", res)
		}

		// Download nested file
		dlReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/download?token=tok_rec&path=/sub/deep.txt", nil)
		dlW := httptest.NewRecorder()
		handler.PublicShareDownloadHandler(dlW, dlReq)
		if dlW.Code != http.StatusOK || dlW.Body.String() != "deep-nested-123" {
			t.Fatalf("expected nested file 'deep-nested-123', got %d %q", dlW.Code, dlW.Body.String())
		}

		// Recursive ZIP includes sub/deep.txt
		zipReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/download?token=tok_rec", nil)
		zipW := httptest.NewRecorder()
		handler.PublicShareDownloadHandler(zipW, zipReq)
		zr, err := zip.NewReader(bytes.NewReader(zipW.Body.Bytes()), int64(zipW.Body.Len()))
		if err != nil {
			t.Fatalf("failed reading recursive ZIP: %v", err)
		}
		foundDeep := false
		for _, f := range zr.File {
			if f.Name == "shared/sub/deep.txt" {
				foundDeep = true
			}
		}
		if !foundDeep {
			t.Fatalf("expected shared/sub/deep.txt in recursive ZIP")
		}

		// Path traversal attempts must be rejected with 400
		for _, badPath := range []string{"/../secret.txt", "/sub/../../secret.txt", "/..\\secret.txt"} {
			tReq := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/download?token=tok_rec&path="+badPath, nil)
			tW := httptest.NewRecorder()
			handler.PublicShareDownloadHandler(tW, tReq)
			if tW.Code != http.StatusBadRequest {
				t.Errorf("expected 400 for traversal path %q, got %d", badPath, tW.Code)
			}
		}
	})
}
