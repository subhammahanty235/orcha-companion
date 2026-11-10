package memory

import (
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
)

// Handlers exposes /api/memories.
type Handlers struct{ Store *Store }

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

func memoryID(r *http.Request) (string, error) {
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		return "", ErrNotFound
	}
	return id, nil
}

// List handles GET /api/memories.
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	ms, err := h.Store.List(r.Context(), auth.UserFrom(r.Context()).ID, r.URL.Query().Get("type"))
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"memories": ms, "semantic_search": h.Store.semantic()})
}

// Create handles POST /api/memories.
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	uid := auth.UserFrom(r.Context()).ID
	var companionID string
	err := h.Store.DB.QueryRow(r.Context(), `SELECT id FROM companions WHERE user_id = $1`, uid).Scan(&companionID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, r, httpx.Errorf(http.StatusConflict, "no_companion", "Create your companion first."))
		return
	}
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	m, err := h.Store.Create(r.Context(), uid, companionID, in)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"memory": m})
}

// Update handles PATCH /api/memories/{id}.
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	id, err := memoryID(r)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	m, err := h.Store.Update(r.Context(), auth.UserFrom(r.Context()).ID, id, in)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"memory": m})
}

// Delete handles DELETE /api/memories/{id}.
func (h *Handlers) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := memoryID(r)
	if err == nil {
		err = h.Store.Delete(r.Context(), auth.UserFrom(r.Context()).ID, id)
	}
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteAll handles DELETE /api/memories.
func (h *Handlers) DeleteAll(w http.ResponseWriter, r *http.Request) {
	n, err := h.Store.DeleteAll(r.Context(), auth.UserFrom(r.Context()).ID)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": n})
}

// Moments handles GET /api/moments: the user's dates from a few days ago to
// two months ahead, for the "coming up" card.
func (h *Handlers) Moments(w http.ResponseWriter, r *http.Request) {
	ms, err := h.Store.Moments(r.Context(), auth.UserFrom(r.Context()).ID, time.Now(), 3, 60)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	if ms == nil {
		ms = []Moment{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"moments": ms})
}
