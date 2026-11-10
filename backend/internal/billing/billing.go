// Package billing is the Stripe subscription integration point. Without
// STRIPE_SECRET_KEY and STRIPE_PRICE_ID every user is on the free plan and
// checkout returns a clear "not configured" error.
//
// It calls the Stripe REST API directly to avoid a dependency for two calls.
// NOTE: this has not been run against a live Stripe account; test it in
// Stripe test mode before taking payments.
package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/config"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
)

// Handlers exposes /api/billing.
type Handlers struct {
	DB         *pgxpool.Pool
	Stripe     config.Stripe
	AppBaseURL string
	Client     *http.Client
}

// Get handles GET /api/billing.
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	var plan, status string
	var end *time.Time
	err := h.DB.QueryRow(r.Context(), `SELECT plan, status, current_period_end FROM subscriptions WHERE user_id = $1`,
		auth.UserFrom(r.Context()).ID).Scan(&plan, &status, &end)
	if err != nil {
		plan, status = "free", "active"
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"plan": plan, "status": status, "current_period_end": end,
		"checkout_available": h.Stripe.Configured()})
}

// Checkout handles POST /api/billing/checkout and returns a Stripe Checkout URL.
func (h *Handlers) Checkout(w http.ResponseWriter, r *http.Request) {
	if !h.Stripe.Configured() {
		httpx.WriteErr(w, r, httpx.Errorf(http.StatusNotImplemented, "billing_not_configured",
			"Payments are not set up on this server yet."))
		return
	}
	u := auth.UserFrom(r.Context())
	form := url.Values{
		"mode":                    {"subscription"},
		"line_items[0][price]":    {h.Stripe.PriceID},
		"line_items[0][quantity]": {"1"},
		"client_reference_id":     {u.ID},
		"customer_email":          {u.Email},
		"success_url":             {h.AppBaseURL + "/app/billing?status=success"},
		"cancel_url":              {h.AppBaseURL + "/app/billing?status=cancelled"},
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := h.stripe(r.Context(), "/v1/checkout/sessions", form, &out); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"url": out.URL})
}

func (h *Handlers) stripe(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com"+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth(h.Stripe.SecretKey, "")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := h.Client
	if c == nil {
		c = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("stripe: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("stripe: status %d: %s", resp.StatusCode, b)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Webhook handles POST /api/billing/webhook from Stripe.
func (h *Handlers) Webhook(w http.ResponseWriter, r *http.Request) {
	if h.Stripe.WebhookSecret == "" {
		httpx.WriteErr(w, r, httpx.ErrNotFound)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		httpx.WriteErr(w, r, httpx.Errorf(http.StatusRequestEntityTooLarge, "request_too_large", "Body too large."))
		return
	}
	if !verifySignature(body, r.Header.Get("Stripe-Signature"), h.Stripe.WebhookSecret, time.Now()) {
		httpx.WriteErr(w, r, httpx.Errorf(http.StatusBadRequest, "bad_signature", "Invalid signature."))
		return
	}
	var ev struct {
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID                string `json:"id"`
				ClientReferenceID string `json:"client_reference_id"`
				Customer          string `json:"customer"`
				Subscription      string `json:"subscription"`
				Status            string `json:"status"`
				CurrentPeriodEnd  int64  `json:"current_period_end"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		httpx.WriteErr(w, r, httpx.Errorf(http.StatusBadRequest, "invalid_json", "Invalid event."))
		return
	}
	o := ev.Data.Object
	switch ev.Type {
	case "checkout.session.completed":
		_, err = h.DB.Exec(r.Context(), `UPDATE subscriptions SET plan = 'premium', status = 'active',
			stripe_customer_id = $2, stripe_subscription_id = $3, updated_at = now() WHERE user_id = $1`,
			o.ClientReferenceID, o.Customer, o.Subscription)
	case "customer.subscription.updated", "customer.subscription.deleted":
		plan := "premium"
		if ev.Type == "customer.subscription.deleted" || (o.Status != "active" && o.Status != "trialing") {
			plan = "free"
		}
		var end *time.Time
		if o.CurrentPeriodEnd > 0 {
			t := time.Unix(o.CurrentPeriodEnd, 0)
			end = &t
		}
		_, err = h.DB.Exec(r.Context(), `UPDATE subscriptions SET plan = $2, status = $3, current_period_end = $4, updated_at = now()
			WHERE stripe_subscription_id = $1`, o.ID, plan, o.Status, end)
	}
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// verifySignature checks a Stripe-Signature header (t=...,v1=...).
func verifySignature(body []byte, header, secret string, now time.Time) bool {
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || now.Sub(time.Unix(t, 0)).Abs() > 5*time.Minute {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + string(body)))
	want := mac.Sum(nil)
	for _, s := range sigs {
		got, err := hex.DecodeString(s)
		if err == nil && hmac.Equal(got, want) {
			return true
		}
	}
	return false
}
