// Command hlctl is the operator CLI: it migrates the database and manages
// households, members and logins. It reads the same environment variables
// as the server, so it works against SQLite and PostgreSQL.
//
//	hlctl init -name Home -admin Alex [-username alex] [-currency USD] [-timezone Asia/Yangon]
//	hlctl add-member -household hh_... -name Sam [-username sam] [-role member|admin]
//	hlctl set-password -username sam             (reset a forgotten password)
//	hlctl set-password -member mem_... -username sam   (give a member a login)
//	hlctl migrate
//
// Passwords are asked for on the terminal without echo. When stdin is not a
// terminal (scripts), the password is read from the first line of stdin.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"

	_ "time/tzdata"

	"golang.org/x/term"

	"github.com/ZayYarNaing98/household-ledger/internal/app"
	"github.com/ZayYarNaing98/household-ledger/internal/config"
	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
)

const usage = `usage: hlctl <command> [flags]

commands:
  init          create a household and its first admin, with a password login
  add-member    add a person to a household, with a password login
  set-password  set or reset a member's username and password
  migrate       apply pending database migrations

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
	case "migrate", "init", "add-member", "set-password":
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
	ctx := context.Background()
	db, closeDB, err := app.OpenDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeDB()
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
		return cmdInit(ctx, svc, args)
	case "add-member":
		return cmdAddMember(ctx, svc, args)
	default: // set-password
		return cmdSetPassword(ctx, svc, args)
	}
}

func cmdInit(ctx context.Context, svc *ledger.Service, args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	name := fs.String("name", "", "household name (required)")
	admin := fs.String("admin", "", "first admin's display name (required)")
	username := fs.String("username", "", "admin's sign-in name (default: from -admin, e.g. alex)")
	currency := fs.String("currency", "USD", "ISO 4217 currency code")
	tz := fs.String("timezone", "UTC", `IANA timezone that decides "today", e.g. Asia/Yangon`)
	fs.Parse(args)

	user, password, err := askLogin(*username, *admin)
	if err != nil {
		return err
	}
	h, m, err := svc.CreateHousehold(ctx, ledger.NewHousehold{
		HouseholdName: *name, Currency: *currency, Timezone: *tz,
		Name: *admin, Username: user, Password: password,
	})
	if err != nil {
		return err
	}
	fmt.Printf("\nhousehold  %s (%s)\nadmin      %s (%s)\n", h.ID, h.Name, m.ID, m.Name)
	printLogin(m)
	return nil
}

func cmdAddMember(ctx context.Context, svc *ledger.Service, args []string) error {
	fs := flag.NewFlagSet("add-member", flag.ExitOnError)
	household := fs.String("household", "", "household ID, e.g. hh_01J... (required)")
	name := fs.String("name", "", "member's display name (required)")
	username := fs.String("username", "", "sign-in name (default: from -name)")
	role := fs.String("role", "member", "member or admin")
	fs.Parse(args)

	if *household == "" || *name == "" {
		return errors.New("-household and -name are required")
	}
	user, password, err := askLogin(*username, *name)
	if err != nil {
		return err
	}
	m, err := svc.AddMember(ctx, ledger.NewMember{
		HouseholdID: *household, Name: *name, Role: ledger.Role(*role), Username: user, Password: password,
	})
	if err != nil {
		return err
	}
	fmt.Printf("\nmember  %s (%s, %s)\n", m.ID, m.Name, m.Role)
	printLogin(m)
	return nil
}

func cmdSetPassword(ctx context.Context, svc *ledger.Service, args []string) error {
	fs := flag.NewFlagSet("set-password", flag.ExitOnError)
	member := fs.String("member", "", "member ID (needed to give a member their first login)")
	username := fs.String("username", "", "sign-in name (required)")
	fs.Parse(args)

	if *username == "" {
		return errors.New("-username is required")
	}
	id := *member
	if id == "" {
		m, err := svc.MemberByUsername(ctx, *username)
		if errors.Is(err, ledger.ErrNotFound) {
			return fmt.Errorf("no member signs in as %q (to give a member a first login, also pass -member)", *username)
		}
		if err != nil {
			return err
		}
		id = m.ID
	}
	password, err := askPassword(ledger.NormalizeUsername(*username))
	if err != nil {
		return err
	}
	m, err := svc.SetCredentials(ctx, id, *username, password)
	if err != nil {
		return err
	}
	fmt.Printf("password set for %s (%s); their other sessions were signed out\n", m.Username, m.Name)
	return nil
}

// askLogin works out the username and asks for a password.
func askLogin(username, displayName string) (string, string, error) {
	if username == "" {
		username = suggestUsername(displayName)
	}
	username = ledger.NormalizeUsername(username)
	if err := ledger.CheckUsername(username); err != nil {
		return "", "", fmt.Errorf("%w (choose one with -username)", err)
	}
	password, err := askPassword(username)
	return username, password, err
}

var nonUsername = regexp.MustCompile(`[^a-z0-9._-]+`)

// suggestUsername turns "Alex Tan" into "alex.tan".
func suggestUsername(name string) string {
	u := nonUsername.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), ".")
	return strings.Trim(u, ".-_")
}

func askPassword(username string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		// Non-interactive: read one line from stdin.
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no password on stdin")
		}
		p := strings.TrimRight(line, "\r\n")
		return p, ledger.CheckNewPassword(p)
	}

	for {
		fmt.Printf("Password for %s: ", username)
		first, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return "", err
		}
		if err := ledger.CheckNewPassword(string(first)); err != nil {
			fmt.Println(" ", err)
			continue
		}
		fmt.Print("Repeat password: ")
		second, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return "", err
		}
		if string(first) != string(second) {
			fmt.Println("  passwords did not match, try again")
			continue
		}
		return string(first), nil
	}
}

func printLogin(m ledger.Member) {
	fmt.Printf("username   %s\n\n", m.Username)
	fmt.Println("Sign in at the web UI with the username and password.")
}
