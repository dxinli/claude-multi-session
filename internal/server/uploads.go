package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dxinli/claude-multi-session/internal/session"
)

const (
	// maxUploadImageBytes bounds one uploaded image. The composer is for
	// screenshots and photos, not arbitrary files.
	maxUploadImageBytes = 10 << 20
	// maxUploadBodyBytes leaves room for multipart boundaries and headers.
	maxUploadBodyBytes = maxUploadImageBytes + (1 << 20)
	// uploadMemoryBytes is what ParseMultipartForm keeps in memory; larger
	// bodies spool to the system temp directory before we copy them.
	uploadMemoryBytes = 1 << 20
	// maxUploadNameBytes bounds the client-supplied display name.
	maxUploadNameBytes = 80
)

// uploadResponse is the path the composer injects into the prompt.
type uploadResponse struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Mime string `json:"mime"`
}

// allowedUploadTypes maps a sniffed MIME type to a safe extension. The
// extension is chosen by us, never by the client.
var allowedUploadTypes = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// handleUpload stores one image under the Session's Working Directory so the
// running claude process can read it without crossing the workspace boundary.
// The page then injects the returned absolute path into the prompt; Claude Code
// treats a pasted image path as an attachment on SSH/remote sessions.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.mgr.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, session.ErrNotFound.Error())
		return
	}
	cwd := strings.TrimSpace(sess.Meta().Cwd)
	if cwd == "" {
		writeError(w, http.StatusBadRequest, "会话没有工作目录")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBodyBytes)
	if err := r.ParseMultipartForm(uploadMemoryBytes); err != nil {
		if tooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "图片超过 10 MiB")
			return
		}
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "缺少 file 字段")
		return
	}
	defer file.Close()

	mime, ext, stagedPath, size, err := stageUpload(file)
	if err != nil {
		if errors.Is(err, errUploadTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "图片超过 10 MiB")
			return
		}
		if errors.Is(err, errUnsupportedImage) {
			writeError(w, http.StatusBadRequest, "只接受 PNG、JPEG、GIF 或 WebP 图片")
			return
		}
		writeError(w, http.StatusInternalServerError, "保存图片失败")
		return
	}
	defer os.Remove(stagedPath)

	cwdAbs, err := filepath.Abs(cwd)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "解析工作目录失败")
		return
	}
	if real, err := filepath.EvalSymlinks(cwdAbs); err == nil {
		cwdAbs = real
	}
	dir := filepath.Join(cwdAbs, ".claude-multi-session", "uploads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "创建上传目录失败")
		return
	}
	// Keep uploads out of git status. The nested .gitignore ignores everything
	// in this directory, including itself, so neither the image nor the helper
	// file shows up in the project.
	ensureUploadDirIgnored(filepath.Dir(dir))
	// A symlinked uploads directory must not let an upload escape the Session's
	// workspace, where claude's Read tool expects it to live.
	dirReal, err := filepath.EvalSymlinks(dir)
	if err != nil || !withinDir(cwdAbs, dirReal) {
		writeError(w, http.StatusBadRequest, "上传目录不在工作目录内")
		return
	}
	finalPath := filepath.Join(dirReal, uploadFileName(header.Filename, ext))
	if !withinDir(dirReal, finalPath) {
		writeError(w, http.StatusBadRequest, "非法的文件名")
		return
	}
	if err := os.Rename(stagedPath, finalPath); err != nil {
		// A rename can fail across filesystems; copy instead.
		if err := copyFile(stagedPath, finalPath); err != nil {
			writeError(w, http.StatusInternalServerError, "保存图片失败")
			return
		}
	}
	abs, err := filepath.Abs(finalPath)
	if err != nil {
		_ = os.Remove(finalPath)
		writeError(w, http.StatusInternalServerError, "解析图片路径失败")
		return
	}
	writeJSON(w, http.StatusCreated, uploadResponse{
		Path: abs,
		Name: safeUploadName(header.Filename, ext),
		Size: size,
		Mime: mime,
	})
}

var (
	errUploadTooLarge   = errors.New("upload too large")
	errUnsupportedImage = errors.New("unsupported image")
)

// stageUpload reads one image into a temp file while sniffing its content type.
// It never trusts the client's Content-Type or extension.
func stageUpload(src multipart.File) (mime, ext, path string, size int64, err error) {
	head := make([]byte, 512)
	n, readErr := io.ReadFull(src, head)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
		return "", "", "", 0, readErr
	}
	head = head[:n]
	mime = http.DetectContentType(head)
	ext, ok := allowedUploadTypes[mime]
	if !ok {
		return "", "", "", 0, errUnsupportedImage
	}
	tmp, err := os.CreateTemp("", "cms-upload-*")
	if err != nil {
		return "", "", "", 0, err
	}
	path = tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(path)
	}
	if _, err := tmp.Write(head); err != nil {
		cleanup()
		return "", "", "", 0, err
	}
	written, err := io.Copy(tmp, io.LimitReader(src, maxUploadImageBytes-int64(len(head))+1))
	if err != nil {
		cleanup()
		return "", "", "", 0, err
	}
	size = int64(len(head)) + written
	if size > maxUploadImageBytes {
		cleanup()
		return "", "", "", 0, errUploadTooLarge
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(path)
		return "", "", "", 0, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = os.Remove(path)
		return "", "", "", 0, err
	}
	return mime, ext, path, size, nil
}

func uploadFileName(clientName, ext string) string {
	base := safeUploadName(clientName, "")
	base = strings.TrimSuffix(base, filepath.Ext(base))
	if base == "" {
		base = "image"
	}
	if len(base) > maxUploadNameBytes {
		base = base[:maxUploadNameBytes]
	}
	var nonce [4]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return time.Now().Format("20060102-150405.000000") + "-" + base + ext
	}
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(nonce[:]) + "-" + base + ext
}

// safeUploadName keeps only the base name and strips characters that make
// terminal paste or shell display confusing. The empty extension argument
// means "keep the client's extension".
func safeUploadName(clientName, ext string) string {
	base := filepath.Base(strings.ReplaceAll(clientName, "\\", "/"))
	base = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '.', r == '-', r == '_', r == ' ':
			return r
		default:
			return -1
		}
	}, base)
	base = strings.TrimSpace(base)
	if ext != "" {
		base = strings.TrimSuffix(base, filepath.Ext(base)) + ext
	}
	if base == "" {
		base = "image" + ext
	}
	return base
}

func withinDir(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ensureUploadDirIgnored creates <service dir>/.gitignore with "*" when it does
// not exist. A pattern of "*" also ignores the .gitignore itself, so the whole
// directory disappears from `git status`.
func ensureUploadDirIgnored(dir string) {
	ignore := filepath.Join(dir, ".gitignore")
	if _, err := os.Stat(ignore); err == nil {
		return
	}
	_ = os.WriteFile(ignore, []byte("*\n"), 0o600)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func tooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr) || strings.Contains(err.Error(), "request body too large")
}
