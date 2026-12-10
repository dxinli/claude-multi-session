package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

// imagesResponse is the image strip's list. It carries metadata only; each
// image's bytes come from GET .../images/{imageID}, so a page with many images
// does not download megabytes of base64 just to render the count.
type imagesResponse struct {
	Images []transcript.PromptImage `json:"images"`
}

// handleImages lists the newest prompt images in a Session's transcript.
// Unknown Sessions are 404; a Session that has not written a transcript yet
// returns an empty list, the same pending treatment the Timeline gets.
func (s *Server) handleImages(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "limit 必须是非负整数")
			return
		}
		limit = n
	}
	images, err := s.mgr.Images(r.PathValue("id"), limit)
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.log.Error("读取图片列表失败", "session", r.PathValue("id"), "err", err)
		writeError(w, http.StatusInternalServerError, "读取图片列表失败")
		return
	}
	if images == nil {
		images = []transcript.PromptImage{}
	}
	writeJSON(w, http.StatusOK, imagesResponse{Images: images})
}

// handleImage serves one decoded prompt image. The ID is opaque to the page;
// the manager rechecks it against the active branch, so a guessed or stale ID
// cannot expose a tool result, a sidechain or a rewound prompt.
func (s *Server) handleImage(w http.ResponseWriter, r *http.Request) {
	data, mediaType, err := s.mgr.Image(r.PathValue("id"), r.PathValue("imageID"))
	if err != nil {
		switch {
		case errors.Is(err, session.ErrNotFound), errors.Is(err, transcript.ErrImageNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		default:
			s.log.Error("读取图片失败", "session", r.PathValue("id"),
				"image", r.PathValue("imageID"), "err", err)
			writeError(w, http.StatusInternalServerError, "读取图片失败")
		}
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	// The ID is content-addressed by its place in an append-only transcript, so
	// the bytes for one ID never change. The browser can cache thumbnails for
	// the rest of the session without another scan of the transcript.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
