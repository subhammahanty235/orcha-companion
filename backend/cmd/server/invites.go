package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/config"
	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
)

const invitesUsage = `usage:
  server invites add [-code NAME] [-uses N] [-days N] [-note TEXT] [-verifies-age]
  server invites list
  server invites revoke CODE

In production (distroless image, no shell):
  sudo docker compose -f compose.prod.yml exec backend /server invites list`

// runInvites manages sign-up invite codes from the command line.
func runInvites(args []string) error {
	if len(args) == 0 {
		return errors.New(invitesUsage)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("invites add", flag.ContinueOnError)
		code := fs.String("code", "", "custom code, e.g. diwali-2026 (default: random)")
		uses := fs.Int("uses", 1, "how many sign-ups it allows (0 = unlimited)")
		days := fs.Int("days", 0, "expires after this many days (0 = never)")
		note := fs.String("note", "", "who or what it is for")
		age := fs.Bool("verifies-age", false, "mark the new user as a verified adult (you vouch for them; random, single-use only)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		c, err := auth.CreateInvite(ctx, db, auth.NewInvite{Code: *code, Note: *note, MaxUses: *uses,
			ValidFor: time.Duration(*days) * 24 * time.Hour, VerifiesAge: *age})
		if err != nil {
			return err
		}
		fmt.Println(c)
		return nil
	case "list":
		list, err := auth.ListInvites(ctx, db)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "CODE\tUSES\tAGE\tEXPIRES\tSTATUS\tNOTE")
		now := time.Now()
		for _, i := range list {
			uses := fmt.Sprintf("%d/∞", i.Uses)
			if i.MaxUses != nil {
				uses = fmt.Sprintf("%d/%d", i.Uses, *i.MaxUses)
			}
			age, expires, status := "", "never", "active"
			if i.VerifiesAge {
				age = "yes"
			}
			if i.ExpiresAt != nil {
				expires = i.ExpiresAt.Format("2006-01-02")
			}
			switch {
			case i.RevokedAt != nil:
				status = "revoked"
			case i.ExpiresAt != nil && i.ExpiresAt.Before(now):
				status = "expired"
			case i.MaxUses != nil && i.Uses >= *i.MaxUses:
				status = "used up"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", i.Code, uses, age, expires, status, i.Note)
		}
		return w.Flush()
	case "revoke":
		if len(args) != 2 {
			return errors.New(invitesUsage)
		}
		if err := auth.RevokeInvite(ctx, db, args[1]); err != nil {
			return err
		}
		fmt.Println("revoked", args[1])
		return nil
	}
	return errors.New(invitesUsage)
}
