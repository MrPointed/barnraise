package httpapi

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/leandrodaf/barnraise/internal/app"
)

// The pictures an item's work made (app.ItemImages). The panel fetches each
// with its token and shows it from memory: an <img> cannot send the token.
func (s *Server) routeImages() {
	s.mux.Handle("GET /v1/items/{id}/images", s.auth(s.guardHTTP("ItemImages", http.HandlerFunc(s.handleItemImages))))
	s.mux.Handle("GET /v1/items/{id}/image", s.auth(s.guardHTTP("ItemImage", http.HandlerFunc(s.handleItemImage))))
	s.mux.Handle("GET /v1/other-work", s.auth(s.guardHTTP("OtherWork", http.HandlerFunc(s.handleOtherWork))))
	s.mux.Handle("GET /v1/knowledge", s.auth(s.guardHTTP("Knowledge", http.HandlerFunc(s.handleKnowledge))))
	s.mux.Handle("POST /v1/knowledge/{id}/restore", s.auth(s.guardHTTP("RestoreNote", http.HandlerFunc(s.handleRestoreNote))))
	s.mux.Handle("POST /v1/knowledge/{id}/retire", s.auth(s.guardHTTP("RetireNote", http.HandlerFunc(s.handleRetireNote))))
	s.mux.Handle("POST /v1/items/verify", s.auth(http.HandlerFunc(s.handleVerifyItem)))
	s.mux.Handle("POST /v1/other-work/{id}/adopt", s.auth(s.guardHTTP("AdoptWork", http.HandlerFunc(s.handleAdopt))))
}

// handleKnowledge lists the project's notes, their use and the latest retrievals.
func (s *Server) handleKnowledge(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, err := s.svc.Knowledge(r.Context(), q.Get("project"), actorFrom(r.Context()), q.Get("item"))
	if err != nil {
		writeAppErr(w, err)
		return
	}
	writeJSON(w, v)
}

// handleVerifyItem runs the checks an item's delivery would run, on the work
// committed now (app.Verify). It answers when they end: minutes, not the
// two of a usual call, so the client waits longer for it.
func (s *Server) handleVerifyItem(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a := actorFrom(r.Context())
	item := q.Get("item")
	if item == "" {
		item = a.ItemID
	}
	if err := app.AuthorizeCall(a, "Verify", app.CallRefs{Project: q.Get("project"), ItemIDs: []string{item}}); err != nil {
		s.denied(r.Context(), a, "Verify", err)
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	v, err := s.svc.Verify(r.Context(), q.Get("project"), a, item)
	if err != nil {
		writeAppErr(w, err)
		return
	}
	writeJSON(w, v)
}

// handleRestoreNote brings a retired note back.
func (s *Server) handleRestoreNote(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.RestoreNote(r.Context(), r.URL.Query().Get("project"), actorFrom(r.Context()), r.PathValue("id")); err != nil {
		writeAppErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// handleRetireNote takes a note out of what agents are given.
func (s *Server) handleRetireNote(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.RetireNote(r.Context(), r.URL.Query().Get("project"), actorFrom(r.Context()), r.PathValue("id"), r.URL.Query().Get("why")); err != nil {
		writeAppErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// handleAdopt takes over another cluster's item (app.Adopt).
func (s *Server) handleAdopt(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Force    bool   `json:"force"`
		Fresh    bool   `json:"fresh"`
		Title    string `json:"title"`
		Body     string `json:"body"`
		Priority string `json:"priority"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "body: "+err.Error())
			return
		}
	}
	it, err := s.svc.Adopt(r.Context(), r.URL.Query().Get("project"), actorFrom(r.Context()), r.PathValue("id"),
		app.AdoptOptions{Force: in.Force, Fresh: in.Fresh, Title: in.Title, Body: in.Body, Priority: in.Priority})
	if err != nil {
		writeAppErr(w, err)
		return
	}
	writeJSON(w, it)
}

// handleOtherWork lists other people's work on the project's repository.
func (s *Server) handleOtherWork(w http.ResponseWriter, r *http.Request) {
	v, err := s.svc.OtherWork(r.URL.Query().Get("project"), actorFrom(r.Context()))
	if err != nil {
		writeAppErr(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) handleItemImages(w http.ResponseWriter, r *http.Request) {
	v, err := s.svc.ItemImages(r.Context(), r.URL.Query().Get("project"), actorFrom(r.Context()), r.PathValue("id"))
	if err != nil {
		writeAppErr(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) handleItemImage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	file := q.Get("path")
	b, rev, err := s.svc.ItemImageBytes(r.Context(), q.Get("project"), actorFrom(r.Context()), r.PathValue("id"), file, q.Get("v") == "before")
	if err != nil {
		writeAppErr(w, err)
		return
	}
	ct := mime.TypeByExtension(strings.ToLower(path.Ext(file)))
	if ct == "" {
		ct = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("X-Content-Type-Options", "nosniff")
	// An SVG opened on its own runs no script and loads nothing.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	// An address that names the commit read always gives the same bytes.
	if want := q.Get("rev"); want != "" && want == rev {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "private, max-age=30")
	}
	_, _ = w.Write(b)
}
