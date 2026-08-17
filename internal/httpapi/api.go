package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jmanoj0905/go-url-shortener/internal/link"
)

const (
	maxBody      = 8 << 10
	storeTimeout = 2 * time.Second
)

type API struct {
	svc     *link.Service
	baseURL string
	log     *slog.Logger
}

func New(svc *link.Service, baseURL string, log *slog.Logger) *API {
	return &API{
		svc:     svc,
		baseURL: strings.TrimRight(baseURL, "/"),
		log:     log,
	}
}

func (a *API) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/shorten", a.shorten)
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /{code}", a.redirect)
	return mux
}

// healthz answers "is this process up", nothing more. It deliberately does
// not ping Postgres or Redis: a redirect served from cache is still a
// working service, and restarting the process would not fix a database
// that is down anyway.
func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	w.Write([]byte("ok"))
}

func (a *API) shorten(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), storeTimeout)
	defer cancel()

	code, err := a.svc.Shorten(ctx, body.URL)
	switch {
	case errors.Is(err, link.ErrBadURL):
		writeErr(w, http.StatusBadRequest, "bad url")
		return
	case err != nil:
		a.log.Error("shorten failed", "err", err)
		writeErr(w, http.StatusServiceUnavailable, "try again")
		return
	}

	a.log.Info("shortened", "code", code)
	writeJSON(w, http.StatusCreated, map[string]string{
		"code":      code,
		"short_url": a.baseURL + "/" + code,
	})
}

func (a *API) redirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	ctx, cancel := context.WithTimeout(r.Context(), storeTimeout)
	defer cancel()

	long, err := a.svc.Resolve(ctx, code)
	switch {
	case errors.Is(err, link.ErrNotFound):
		writeErr(w, http.StatusNotFound, "code not found")
		return
	case err != nil:
		a.log.Error("resolve failed", "code", code, "err", err)
		writeErr(w, http.StatusServiceUnavailable, "try again")
		return
	}

	// 302 and not 301: a permanent redirect gets cached by the browser
	// forever, and then we could never change or revoke a link.
	http.Redirect(w, r, long, http.StatusFound)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
