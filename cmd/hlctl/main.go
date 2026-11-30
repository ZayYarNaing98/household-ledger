// Command hlctl is the operator CLI: it migrates the database and creates
// households and members. It reads the same environment variables as the
// server, so it works against local SQLite and against D1.
//
//	hlctl migrate
//	hlctl init -name Home -admin Alex [-currency USD] [-timezone Asia/Bangkok]
//	hlctl add-member -household hh_... -name Sam [-role member|admin]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	_ "time/tzdata"

	"github.com/ZayYarNaing98/household-ledger/internal/app"
	"github.com/ZayYarNaing98/household-ledger/internal/config"
	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
)

const usage = `usage: hlctl <command> [flags]

commands:
  migrate      apply pending database migrations
  init         create a household and its first admin, print the admin's API token
  add-member   add a person to a household, print their API token

Run "hlctl <command> -h" for a command's flags.`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(cmd string, args []string) error {
	// Reject unknown commands before touching the database.
	switch cmd {
	case "migrate", "init", "add-member":
	case "-h", "--help", "help":
		fmt.Println(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", cmd, usage)
	}

	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	db, closeDB, err := app.OpenDB(cfg)
	if err != nil {
		return err
	}
	defer closeDB()
	ctx := context.Background()
	svc := ledger.NewService(store.New(db))

	// Every command needs the tables, so apply pending migrations first.
	// It is a no-op when the schema is already up to date.
	applied, err := app.Migrate(ctx, db)
	if err != nil {
		return err
	}
	for _, name := range applied {
		fmt.Println("applied", name)
	}

	switch cmd {
	case "migrate":
		if len(applied) == 0 {
			fmt.Println("already up to date")
		}
		return nil

	case "init":
		fs := flag.NewFlagSet("init", flag.ExitOnError)
		name := fs.String("name", "", "household name (required)")
		admin := fs.String("admin", "", "first admin's name (required)")
		currency := fs.String("currency", "USD", "ISO 4217 currency code")
		tz := fs.String("timezone", "UTC", `IANA timezone that decides "today", e.g. Asia/Bangkok`)
		fs.Parse(args)

		h, m, token, err := svc.CreateHousehold(ctx, ledger.NewHousehold{
			Name: *name, Currency: *currency, Timezone: *tz, AdminName: *admin,
		})
		if err != nil {
			return err
		}
		fmt.Printf("household  %s (%s)\nadmin      %s (%s)\ntoken      %s\n\nSave the token now: it is not shown again.\n",
			h.ID, h.Name, m.ID, m.Name, token)
		return nil

	case "add-member":
		fs := flag.NewFlagSet("add-member", flag.ExitOnError)
		household := fs.String("household", "", "household ID, e.g. hh_01J... (required)")
		name := fs.String("name", "", "member's name (required)")
		role := fs.String("role", "member", "member or admin")
		fs.Parse(args)

		m, token, err := svc.AddMember(ctx, *household, *name, ledger.Role(*role))
		if err != nil {
			return err
		}
		fmt.Printf("member  %s (%s, %s)\ntoken   %s\n\nSave the token now: it is not shown again.\n",
			m.ID, m.Name, m.Role, token)
		return nil

	default:
		return fmt.Errorf("unknown command %q\n\n%s", cmd, usage)
	}
}
