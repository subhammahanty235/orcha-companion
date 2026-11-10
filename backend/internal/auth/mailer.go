package auth

import (
	"context"
	"log/slog"
)

// Mailer sends account emails. Plug in an email provider (Postmark, SES,
// Resend...) by implementing this interface.
type Mailer interface {
	SendPasswordReset(ctx context.Context, to, link string) error
}

// LogMailer writes emails to the log instead of sending them. For local
// development only: in production the reset link must not go to logs.
type LogMailer struct{ Log *slog.Logger }

// SendPasswordReset logs the link.
func (m LogMailer) SendPasswordReset(_ context.Context, to, link string) error {
	m.Log.Warn("DEV MAILER: password reset email (not sent)", "to", to, "link", link)
	return nil
}

// DisabledMailer is used in production when no email provider is set up.
// Reset requests are accepted (so the response does not reveal which emails
// exist) but nothing is sent.
type DisabledMailer struct{ Log *slog.Logger }

// SendPasswordReset drops the email.
func (m DisabledMailer) SendPasswordReset(context.Context, string, string) error {
	m.Log.Error("password reset requested but no email provider is configured")
	return nil
}
