package auth

import (
	"context"
	"net/http"

	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
)

// Handlers exposes the auth endpoints.
type Handlers struct {
	Svc *Service
	// Limiter throttles credential endpoints per client IP.
	Limiter    *httpx.RateLimiter
	TrustProxy bool
	// HasCompanion tells /me whether onboarding is complete.
	HasCompanion func(ctx context.Context, userID string) (bool, error)
}

func (h *Handlers) limit(w http.ResponseWriter, r *http.Request) bool {
	if !h.Limiter.Allow("auth:" + httpx.ClientIP(r, h.TrustProxy)) {
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return false
	}
	return true
}

// Register handles POST /api/auth/register.
func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	if !h.limit(w, r) {
		return
	}
	var in RegisterInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	u, tok, err := h.Svc.Register(r.Context(), in, r.UserAgent())
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	h.Svc.SetCookie(w, tok)
	httpx.JSON(w, http.StatusCreated, map[string]any{"user": u, "has_companion": false})
}

// Login handles POST /api/auth/login.
func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	if !h.limit(w, r) {
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	u, tok, err := h.Svc.Login(r.Context(), in.Email, in.Password, r.UserAgent())
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	has, err := h.HasCompanion(r.Context(), u.ID)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	h.Svc.SetCookie(w, tok)
	httpx.JSON(w, http.StatusOK, map[string]any{"user": u, "has_companion": has})
}

// Logout handles POST /api/auth/logout. It works without a valid session so
// a stale cookie can always be cleared.
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		if err := h.Svc.Logout(r.Context(), c.Value); err != nil {
			httpx.WriteErr(w, r, err)
			return
		}
	}
	h.Svc.ClearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// Me handles GET /api/auth/me.
func (h *Handlers) Me(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r.Context())
	has, err := h.HasCompanion(r.Context(), u.ID)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"user": u, "has_companion": has})
}

// ForgotPassword handles POST /api/auth/forgot-password. The response is the
// same whether or not the email exists.
func (h *Handlers) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	if !h.limit(w, r) {
		return
	}
	var in struct {
		Email string `json:"email"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	if err := h.Svc.RequestPasswordReset(r.Context(), in.Email); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]string{"status": "If an account exists for this email, a reset link is on its way."})
}

// ResetPassword handles POST /api/auth/reset-password.
func (h *Handlers) ResetPassword(w http.ResponseWriter, r *http.Request) {
	if !h.limit(w, r) {
		return
	}
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	if err := h.Svc.ResetPassword(r.Context(), in.Token, in.Password); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
