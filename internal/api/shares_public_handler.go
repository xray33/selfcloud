package api

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"selfcloud/internal/audit"
	"selfcloud/internal/domain"
	"selfcloud/internal/metrics"
	"selfcloud/internal/pathutil"
	"selfcloud/internal/security"
)

const (
	errMsgShareNotFoundOrExpired = "Public share link not found or expired"
	errMsgShareTargetMissing     = "Shared file or folder no longer exists"
)

var (
	errInvalidShareSubpath = errors.New("invalid share path")
	errSubdirNotAllowed    = errors.New("subdirectory access is not allowed for this share")
)

type PublicShareInfo struct {
	Token          string     `json:"token"`
	Name           string     `json:"name"`
	IsDir          bool       `json:"is_dir"`
	IncludeSubdirs bool       `json:"include_subdirs"`
	Size           int64      `json:"size"`
	MTime          time.Time  `json:"mtime"`
	ContentType    string     `json:"content_type"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
}

type PublicShareItem struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	IsDir       bool      `json:"is_dir"`
	Size        int64     `json:"size"`
	MTime       time.Time `json:"mtime"`
	ContentType string    `json:"content_type"`
}

// PublicShareInfoHandler returns public unauthenticated metadata for a share token.
func (h *SharesHandler) PublicShareInfoHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	token := r.URL.Query().Get("token")
	if token == "" {
		token = path.Base(r.URL.Path)
	}

	share, node, ok := h.loadActiveShareRoot(w, r, token)
	if !ok {
		return
	}

	writeJSON(w, http.StatusOK, h.buildPublicShareInfo(r.Context(), share, node))
}

// PublicShareFilesHandler returns read-only directory contents for a public directory share.
func (h *SharesHandler) PublicShareFilesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	token := r.URL.Query().Get("token")
	share, rootNode, ok := h.loadActiveShareRoot(w, r, token)
	if !ok {
		return
	}

	if !share.IsDir || !rootNode.IsDir {
		writeJSONError(w, http.StatusBadRequest, "Share is not a directory")
		return
	}

	relSubpath, fullPath, err := resolveShareSubpath(share, r.URL.Query().Get("path"), true)
	if err != nil {
		writeSubpathError(w, err)
		return
	}

	targetNode, err := h.nodeRepo.GetByPath(r.Context(), share.UserID, fullPath)
	if err != nil || targetNode == nil {
		writeJSONError(w, http.StatusNotFound, "Directory not found in shared folder")
		return
	}
	if !targetNode.IsDir {
		writeJSONError(w, http.StatusBadRequest, "Requested path is not a directory")
		return
	}

	children, err := h.nodeRepo.ListByParentPath(r.Context(), share.UserID, targetNode.Path)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Failed to list shared directory contents")
		return
	}

	items := buildPublicShareItems(share, targetNode.ID, children)
	audit.Record(r.Context(), "public_share_list_dir", fullPath,
		fmt.Sprintf("Public visitor listed shared directory %q (subpath %q, %d items)", share.Path, relSubpath, len(items)))

	writeJSON(w, http.StatusOK, map[string]any{
		"share":        h.buildPublicShareInfo(r.Context(), share, rootNode),
		"current_path": relSubpath,
		"items":        items,
	})
}

// PublicShareDownloadHandler allows unauthenticated visitors to download a shared file,
// a single file within a shared directory, or a ZIP archive of a shared directory.
func (h *SharesHandler) PublicShareDownloadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	token := extractDownloadToken(r)
	share, rootNode, ok := h.loadActiveShareRoot(w, r, token)
	if !ok {
		return
	}

	owner, err := h.userRepo.GetByID(r.Context(), share.UserID)
	if err != nil || owner == nil {
		writeJSONError(w, http.StatusNotFound, "Share owner account no longer exists")
		return
	}

	rawSubpath := r.URL.Query().Get("path")
	if !share.IsDir || !rootNode.IsDir {
		if rawSubpath != "" && rawSubpath != "/" {
			writeJSONError(w, http.StatusBadRequest, "Subpath is not supported for file shares")
			return
		}
		h.servePublicFile(w, r, owner, rootNode)
		return
	}

	h.servePublicDirDownload(w, r, share, owner, rawSubpath)
}

func (h *SharesHandler) servePublicDirDownload(w http.ResponseWriter, r *http.Request, share *domain.Share, owner *domain.User, rawSubpath string) {
	relSubpath, fullPath, err := resolveShareSubpath(share, rawSubpath, false)
	if err != nil {
		writeSubpathError(w, err)
		return
	}

	targetNode, err := h.nodeRepo.GetByPath(r.Context(), share.UserID, fullPath)
	if err != nil || targetNode == nil {
		writeJSONError(w, http.StatusNotFound, errMsgShareTargetMissing)
		return
	}

	// Hide subdirectories completely when IncludeSubdirs is false so folder names cannot be probed.
	if targetNode.IsDir && !share.IncludeSubdirs && relSubpath != "/" {
		writeJSONError(w, http.StatusNotFound, errMsgShareTargetMissing)
		return
	}

	if targetNode.IsDir {
		h.servePublicZip(w, r, share, owner, targetNode)
		return
	}

	h.servePublicFile(w, r, owner, targetNode)
}

func (h *SharesHandler) servePublicZip(w http.ResponseWriter, r *http.Request, share *domain.Share, owner *domain.User, node *domain.Node) {
	archiveName := fmt.Sprintf("%s.zip", path.Base(node.Path))
	if node.Path == "/" {
		archiveName = "shared_root.zip"
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", pathutil.FormatContentDisposition("attachment", archiveName))

	zipWriter := zip.NewWriter(w)
	defer zipWriter.Close()

	fh := &FilesHandler{nodeRepo: h.nodeRepo, storage: h.storage, logger: h.logger}
	_ = fh.addFolderToZipWithOptions(r.Context(), owner, node.Path, zipWriter, share.IncludeSubdirs)
	audit.Record(r.Context(), "public_share_download_zip", node.Path,
		fmt.Sprintf("Public visitor downloaded ZIP archive for shared folder %q (owner: %s, recursive: %t)", node.Path, owner.Username, share.IncludeSubdirs))
}

func (h *SharesHandler) servePublicFile(w http.ResponseWriter, r *http.Request, owner *domain.User, node *domain.Node) {
	rc, err := h.storage.Read(owner.Username, node.Path)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "Shared file storage read error")
		return
	}
	defer rc.Close()

	w.Header().Set("ETag", fmt.Sprintf("%q", node.ETag))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if node.ContentType != "" {
		w.Header().Set("Content-Type", node.ContentType)
	}
	w.Header().Set("Content-Disposition", pathutil.FormatContentDisposition("attachment", path.Base(node.Path)))

	metrics.BlobBytesDownloaded.WithLabelValues("share").Add(float64(node.Size))
	audit.Record(r.Context(), "public_share_download", node.Path,
		fmt.Sprintf("Public visitor downloaded shared file %q (owner: %s)", node.Path, owner.Username))
	http.ServeContent(w, r, path.Base(node.Path), node.MTime, rc)
}

func (h *SharesHandler) loadActiveShareRoot(w http.ResponseWriter, r *http.Request, token string) (*domain.Share, *domain.Node, bool) {
	if token == "" {
		writeJSONError(w, http.StatusNotFound, errMsgShareNotFoundOrExpired)
		return nil, nil, false
	}

	share, err := h.shareRepo.GetByToken(r.Context(), token)
	if err != nil || share == nil || share.IsExpired() {
		writeJSONError(w, http.StatusNotFound, errMsgShareNotFoundOrExpired)
		return nil, nil, false
	}

	node, err := h.nodeRepo.GetByPath(r.Context(), share.UserID, share.Path)
	if err != nil || node == nil {
		writeJSONError(w, http.StatusNotFound, errMsgShareTargetMissing)
		return nil, nil, false
	}

	return share, node, true
}

func (h *SharesHandler) buildPublicShareInfo(ctx context.Context, share *domain.Share, node *domain.Node) PublicShareInfo {
	size := node.Size
	if share.IsDir && !share.IncludeSubdirs {
		size = h.directFilesSize(ctx, share.UserID, node.Path)
	}

	return PublicShareInfo{
		Token:          share.Token,
		Name:           path.Base(share.Path),
		IsDir:          share.IsDir,
		IncludeSubdirs: share.IncludeSubdirs,
		Size:           size,
		MTime:          node.MTime,
		ContentType:    node.ContentType,
		ExpiresAt:      share.ExpiresAt,
	}
}

func (h *SharesHandler) directFilesSize(ctx context.Context, userID int64, dirPath string) int64 {
	children, err := h.nodeRepo.ListByParentPath(ctx, userID, dirPath)
	if err != nil {
		return 0
	}
	var total int64
	for _, c := range children {
		if !c.IsDir {
			total += c.Size
		}
	}
	return total
}

func buildPublicShareItems(share *domain.Share, parentNodeID int64, children []*domain.Node) []PublicShareItem {
	shareRoot := pathutil.NormalizePath(share.Path)
	items := make([]PublicShareItem, 0, len(children))

	for _, child := range children {
		if child.Path == "/" || child.Name == "" || child.ID == parentNodeID {
			continue
		}
		if child.IsDir && !share.IncludeSubdirs {
			continue
		}
		items = append(items, PublicShareItem{
			Name:        child.Name,
			Path:        shareRelativePath(shareRoot, child.Path),
			IsDir:       child.IsDir,
			Size:        child.Size,
			MTime:       child.MTime,
			ContentType: child.ContentType,
		})
	}
	return items
}

func shareRelativePath(shareRoot, fullPath string) string {
	normFull := pathutil.NormalizePath(fullPath)
	if normFull == shareRoot {
		return "/"
	}
	rel := strings.TrimPrefix(normFull, shareRoot)
	if !strings.HasPrefix(rel, "/") {
		return "/" + rel
	}
	return rel
}

func resolveShareSubpath(share *domain.Share, rawSubpath string, forListing bool) (relSubpath, fullPath string, err error) {
	if rawSubpath == "" {
		rawSubpath = "/"
	}
	if strings.ContainsAny(rawSubpath, "\\\x00") || security.HasTraversalSegment(rawSubpath) {
		return "", "", errInvalidShareSubpath
	}

	relSubpath = pathutil.NormalizePath(rawSubpath)
	if !share.IncludeSubdirs && relSubpath != "/" {
		if forListing || path.Dir(relSubpath) != "/" {
			return "", "", errSubdirNotAllowed
		}
	}

	shareRoot := pathutil.NormalizePath(share.Path)
	if relSubpath == "/" {
		fullPath = shareRoot
	} else {
		fullPath = pathutil.NormalizePath(path.Join(shareRoot, relSubpath))
	}

	if !security.IsPathContained(shareRoot, fullPath, "/") {
		return "", "", errInvalidShareSubpath
	}
	if err := pathutil.ValidatePathLength(fullPath); err != nil {
		return "", "", errInvalidShareSubpath
	}

	return relSubpath, fullPath, nil
}

func writeSubpathError(w http.ResponseWriter, err error) {
	if errors.Is(err, errSubdirNotAllowed) {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSONError(w, http.StatusBadRequest, err.Error())
}

func extractDownloadToken(r *http.Request) string {
	token := r.URL.Query().Get("token")
	if token != "" {
		return token
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) >= 2 {
		return parts[len(parts)-2]
	}
	return ""
}
