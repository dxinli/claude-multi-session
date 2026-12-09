package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxFSEntries bounds one directory listing. The picker filters client-side;
// a directory with tens of thousands of folders is unusable anyway.
const maxFSEntries = 1000

// fsEntry is one selectable folder in the New Session dialog.
type fsEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
}

type fsResponse struct {
	// Path is the absolute directory that was listed. Empty means the roots.
	Path string `json:"path"`
	// Parent is Path's parent, for a ".." row; empty at the root.
	Parent string `json:"parent,omitempty"`
	// Entries are folders only. Files are not selectable as a Working Directory
	// and would only add noise.
	Entries []fsEntry `json:"entries"`
	// Truncated reports that the directory held more than maxFSEntries.
	Truncated bool `json:"truncated,omitempty"`
}

// handleFS lists the folders under one directory for the visual Working
// Directory picker. No path lists the configured roots. Roots are a
// convenience, not a sandbox (DESIGN §11): any absolute directory the service
// user can read is allowed, exactly like Create.
func (s *Server) handleFS(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	if raw == "" {
		entries := make([]fsEntry, 0, len(s.cfg.Roots))
		for _, root := range s.cfg.Roots {
			st, err := os.Stat(root)
			if err != nil || !st.IsDir() {
				continue
			}
			abs, err := filepath.Abs(root)
			if err != nil {
				continue
			}
			entries = append(entries, fsEntry{Name: folderName(abs), Path: abs, IsDir: true})
		}
		sortFSEntries(entries)
		writeJSON(w, http.StatusOK, fsResponse{Entries: entries})
		return
	}
	if !filepath.IsAbs(raw) {
		writeError(w, http.StatusBadRequest, "path 必须是绝对路径")
		return
	}
	dir := filepath.Clean(raw)
	st, err := os.Stat(dir)
	if err != nil {
		writeError(w, http.StatusBadRequest, "目录不可访问: "+err.Error())
		return
	}
	if !st.IsDir() {
		writeError(w, http.StatusBadRequest, "不是目录: "+dir)
		return
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取目录失败: "+err.Error())
		return
	}
	entries := make([]fsEntry, 0, len(list))
	for _, entry := range list {
		path := filepath.Join(dir, entry.Name())
		isDir := entry.IsDir()
		if !isDir && entry.Type()&os.ModeSymlink != 0 {
			// A symlink to a folder should be usable; resolve just this entry.
			if info, statErr := os.Stat(path); statErr == nil {
				isDir = info.IsDir()
			}
		}
		if !isDir {
			continue
		}
		entries = append(entries, fsEntry{Name: entry.Name(), Path: path, IsDir: true})
	}
	truncated := false
	if len(entries) > maxFSEntries {
		entries = entries[:maxFSEntries]
		truncated = true
	}
	sortFSEntries(entries)
	resp := fsResponse{Path: dir, Parent: filepath.Dir(dir), Entries: entries, Truncated: truncated}
	if dir == filepath.Dir(dir) {
		resp.Parent = ""
	}
	writeJSON(w, http.StatusOK, resp)
}

func sortFSEntries(entries []fsEntry) {
	sort.Slice(entries, func(i, j int) bool {
		a, b := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if a != b {
			return a < b
		}
		return entries[i].Name < entries[j].Name
	})
}

// folderName is the last path segment, with "/" named explicitly.
func folderName(path string) string {
	base := filepath.Base(path)
	if base == "." || base == string(filepath.Separator) {
		return path
	}
	return base
}
