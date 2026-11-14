package companion

import (
	"net/http"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
)

// Handlers exposes /api/companion.
type Handlers struct{ Store *Store }

// respond sends the companion and what she wears today (her saved
// appearance stays as the user set it; the avatar shows today's look).
func (h *Handlers) respond(w http.ResponseWriter, r *http.Request, status int, c *Companion, err error) {
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	today, err := TodayLook(r.Context(), h.Store.DB, c.UserID, c.Appearance, time.Now())
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"companion": c, "today": today})
}

// Create handles POST /api/companion.
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	var in CreateInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	u := auth.UserFrom(r.Context())
	c, err := h.Store.Create(r.Context(), u.ID, u.AgeVerified, in)
	h.respond(w, r, http.StatusCreated, c, err)
}

// Get handles GET /api/companion.
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	c, err := h.Store.Get(r.Context(), auth.UserFrom(r.Context()).ID)
	h.respond(w, r, http.StatusOK, c, err)
}

// ResetLook handles DELETE /api/companion/look: she wears her saved outfit
// and colour right away, for the rest of her day (instead of her daily look
// or an outfit asked for in chat).
func (h *Handlers) ResetLook(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	c, err := h.Store.Get(r.Context(), u.ID)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	if err := WearSaved(r.Context(), h.Store.DB, u.ID, c.Appearance, time.Now()); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	h.respond(w, r, http.StatusOK, c, nil)
}

// UpdateIdentity handles PATCH /api/companion.
func (h *Handlers) UpdateIdentity(w http.ResponseWriter, r *http.Request) {
	var in Identity
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	c, err := h.Store.UpdateIdentity(r.Context(), auth.UserFrom(r.Context()).ID, in)
	h.respond(w, r, http.StatusOK, c, err)
}

// UpdateAppearance handles PATCH /api/companion/appearance.
func (h *Handlers) UpdateAppearance(w http.ResponseWriter, r *http.Request) {
	var in Appearance
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	u := auth.UserFrom(r.Context())
	c, err := h.Store.UpdateAppearance(r.Context(), u.ID, u.AgeVerified, in)
	h.respond(w, r, http.StatusOK, c, err)
}

// UpdatePersonality handles PATCH /api/companion/personality.
func (h *Handlers) UpdatePersonality(w http.ResponseWriter, r *http.Request) {
	var in Personality
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	c, err := h.Store.UpdatePersonality(r.Context(), auth.UserFrom(r.Context()).ID, in)
	h.respond(w, r, http.StatusOK, c, err)
}

// UpdateRelationship handles PATCH /api/companion/preferences.
func (h *Handlers) UpdateRelationship(w http.ResponseWriter, r *http.Request) {
	var in Relationship
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	c, err := h.Store.UpdateRelationship(r.Context(), auth.UserFrom(r.Context()).ID, in)
	h.respond(w, r, http.StatusOK, c, err)
}
