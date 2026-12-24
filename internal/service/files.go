package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hark-pool/internal/crypto"
	"hark-pool/internal/db"
	"hark-pool/internal/model"
)

const MaxFileBytes = 50 * 1024 * 1024 // 50 MB

var safeExtRe = regexp.MustCompile(`^\.[a-z0-9]{1,10}$`)

type FileService struct {
	store    *db.Store
	keys     *crypto.KeyRing
	filesDir string
}

func NewFileService(store *db.Store, keys *crypto.KeyRing, filesDir string) (*FileService, error) {
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return nil, fmt.Errorf("create files dir: %w", err)
	}
	return &FileService{
		store:    store,
		keys:     keys,
		filesDir: filesDir,
	}, nil
}

func (f *FileService) SaveBytes(ctx context.Context, direction, originalName, mediaType string, data []byte, taskID, projectID, accountID string) (*model.FileRecord, error) {
	if len(data) > MaxFileBytes {
		return nil, fmt.Errorf("file exceeds max size of %d bytes", MaxFileBytes)
	}
	originalName = filepath.Base(strings.TrimSpace(originalName))
	if originalName == "" || originalName == "." || originalName == "/" {
		originalName = "file.bin"
	}
	if strings.TrimSpace(mediaType) == "" {
		mediaType = mime.TypeByExtension(filepath.Ext(originalName))
	}
	if strings.TrimSpace(mediaType) == "" {
		mediaType = http.DetectContentType(data)
	}
	if idx := strings.IndexByte(mediaType, ';'); idx > 0 {
		mediaType = strings.TrimSpace(mediaType[:idx])
	}

	ext := strings.ToLower(filepath.Ext(originalName))
	if !safeExtRe.MatchString(ext) {
		if exts, err := mime.ExtensionsByType(mediaType); err == nil && len(exts) > 0 {
			ext = exts[0]
		} else {
			ext = ".bin"
		}
	}

	randID, err := crypto.RandomHex(8)
	if err != nil {
		return nil, err
	}
	fileID := "fil_" + randID
	storedName := fileID + ext
	destPath := filepath.Join(f.filesDir, storedName)
	tmpPath := destPath + ".tmp"

	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return nil, fmt.Errorf("write file: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("rename file: %w", err)
	}

	sum := sha256.Sum256(data)
	rec := model.FileRecord{
		ID:           fileID,
		TaskID:       taskID,
		ProjectID:    projectID,
		AccountID:    accountID,
		Direction:    direction,
		OriginalName: originalName,
		StoredName:   storedName,
		MediaType:    mediaType,
		SizeBytes:    int64(len(data)),
		SHA256:       hex.EncodeToString(sum[:]),
		CreatedAt:    model.NowUnix(),
	}
	if err := f.store.CreateFile(ctx, rec); err != nil {
		_ = os.Remove(destPath)
		return nil, err
	}
	rec.DownloadURL = f.SignedDownloadURL(ctx, rec.ID, "")
	return &rec, nil
}

func (f *FileService) SaveReader(ctx context.Context, direction, originalName, mediaType string, r io.Reader, taskID, projectID, accountID string) (*model.FileRecord, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileBytes {
		return nil, fmt.Errorf("file exceeds max size of %d bytes", MaxFileBytes)
	}
	return f.SaveBytes(ctx, direction, originalName, mediaType, data, taskID, projectID, accountID)
}

func (f *FileService) ReadBytes(ctx context.Context, fileID string) (*model.FileRecord, []byte, error) {
	rec, err := f.store.GetFile(ctx, fileID)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(filepath.Join(f.filesDir, rec.StoredName))
	if err != nil {
		return nil, nil, err
	}
	return rec, data, nil
}

func (f *FileService) DiskPath(rec *model.FileRecord) string {
	return filepath.Join(f.filesDir, rec.StoredName)
}

func (f *FileService) SignedDownloadURL(ctx context.Context, fileID, requestBaseURL string) string {
	cfg, _ := f.store.GetRuntimeSettings(ctx)
	ttl := time.Duration(cfg.FileURLTTLMinutes) * time.Minute
	if ttl < 5*time.Minute {
		ttl = 2 * time.Hour
	}
	exp := time.Now().Add(ttl).Unix()
	sig := f.keys.SignFileURL(fileID, exp)
	rel := fmt.Sprintf("/api/files/%s?exp=%d&sig=%s", fileID, exp, sig)
	base := strings.TrimRight(cfg.PublicBaseURL, "/")
	if base == "" {
		base = strings.TrimRight(requestBaseURL, "/")
	}
	if base == "" {
		return rel
	}
	return base + rel
}

func (f *FileService) VerifySignedDownload(fileID, expStr, sig string) bool {
	return f.keys.VerifyFileURL(fileID, expStr, sig)
}

func (f *FileService) AttachDownloadURLs(ctx context.Context, files []model.FileRecord, requestBaseURL string) []model.FileRecord {
	for i := range files {
		files[i].DownloadURL = f.SignedDownloadURL(ctx, files[i].ID, requestBaseURL)
	}
	return files
}
