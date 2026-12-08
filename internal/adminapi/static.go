package adminapi

import (
	"bytes"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"deliverybot/web"
)

func (s *Server) redirectAdmin(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/admin/", http.StatusPermanentRedirect)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "método não permitido", nil)
		return
	}
	fsys, err := s.webFS()
	if err != nil {
		s.log.Error("abrir arquivos do painel", "err", err, "dir", s.cfg.Web.Dir)
		writeError(w, http.StatusServiceUnavailable, "web_unavailable", "painel indisponível", nil)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/admin/")
	rel = strings.TrimPrefix(rel, "/")
	clean := path.Clean("/" + rel)
	if clean == "/" || clean == "." {
		s.serveWebFile(w, r, fsys, "index.html")
		return
	}
	clean = strings.TrimPrefix(clean, "/")
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") {
			http.NotFound(w, r)
			return
		}
	}
	if st, err := fs.Stat(fsys, clean); err == nil && !st.IsDir() {
		s.serveWebFile(w, r, fsys, clean)
		return
	}
	// SPA: rotas sem extensão caem no index; assets ausentes são 404.
	if path.Ext(clean) != "" {
		http.NotFound(w, r)
		return
	}
	s.serveWebFile(w, r, fsys, "index.html")
}

func (s *Server) webFS() (fs.FS, error) {
	if s.cfg.Web.Embed {
		return web.FS(), nil
	}
	dir := s.cfg.Web.Dir
	if dir == "" {
		dir = "./web"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		if err == nil {
			err = fs.ErrInvalid
		}
		return nil, err
	}
	return os.DirFS(abs), nil
}

func (s *Server) serveWebFile(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	if strings.HasSuffix(strings.ToLower(name), ".html") {
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, name, modTime(fsys, name), bytes.NewReader(data))
}

func modTime(fsys fs.FS, name string) (t time.Time) {
	if st, err := fs.Stat(fsys, name); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}
