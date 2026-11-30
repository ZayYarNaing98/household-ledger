// Command hlctl is the operator CLI: it migrates the database and manages
// households, members and logins. It reads the same environment variables
// as the server, so it works against local SQLite and against D1.
//
//	hlctl init -name Home -admin Alex [-username alex] [-currency USD] [-timezone Asia/Yangon]
//	hlctl add-member -household hh_... -name Sam [-username sam] [-role member|admin]
//	hlctl set-password -username sam             (reset a forgotten password)
//	hlctl set-password -member mem_... -username sam   (give a member a login)
//	hlctl discord-register   (needs DISCORD_APP_ID, DISCORD_BOT_TOKEN; optional DISCORD_GUILD_ID)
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
	"github.com/ZayYarNaing98/household-ledger/internal/chatops/discord"
	"github.com/ZayYarNaing98/household-ledger/internal/config"
	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
)

const usage = `usage: hlctl <command> [flags]

commands:
  init              create a household and its first admin, with a password login
  add-member        add a person to a household, with a password login
  set-password      set or reset a member's username and password
  discord-register  register the Discord slash commands
  migrate           apply pending database migrations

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
	case "discord-register":
		return cmdDiscordRegister()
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
	h, m, token, err := svc.CreateHousehold(ctx, ledger.NewHousehold{
		Name: *name, Currency: *currency, Timezone: *tz, AdminName: *admin,
	})
	if err != nil {
		return err
	}
	if password != "" {
		if m, err = svc.SetCredentials(ctx, m.ID, user, password); err != nil {
			return fmt.Errorf("household created, but setting the password failed: %w", err)
		}
	}
	fmt.Printf("\nhousehold  %s (%s)\nadmin      %s (%s)\n", h.ID, h.Name, m.ID, m.Name)
	printLogin(m, token)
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
	m, token, err := svc.AddMember(ctx, *household, *name, ledger.Role(*role))
	if err != nil {
		return err
	}
	if password != "" {
		if m, err = svc.SetCredentials(ctx, m.ID, user, password); err != nil {
			return fmt.Errorf("member created, but setting the password failed: %w", err)
		}
	}
	fmt.Printf("\nmember  %s (%s, %s)\n", m.ID, m.Name, m.Role)
	printLogin(m, token)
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
	password, err := askPassword(ledger.NormalizeUsername(*username), false)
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

// askLogin works out the username and asks for a password. An empty password
// skips the login (the member then uses the API token or chat only).
func askLogin(username, displayName string) (string, string, error) {
	if username == "" {
		username = suggestUsername(displayName)
	}
	username = ledger.NormalizeUsername(username)
	if err := ledger.CheckUsername(username); err != nil {
		return "", "", fmt.Errorf("%w (choose one with -username)", err)
	}
	password, err := askPassword(username, true)
	return username, password, err
}

var nonUsername = regexp.MustCompile(`[^a-z0-9._-]+`)

// suggestUsername turns "Alex Tan" into "alex.tan".
func suggestUsername(name string) string {
	u := nonUsername.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), ".")
	return strings.Trim(u, ".-_")
}

func askPassword(username string, optional bool) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		// Non-interactive: read one line from stdin.
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			if optional {
				return "", nil
			}
			return "", errors.New("no password on stdin")
		}
		p := strings.TrimRight(line, "\r\n")
		if p == "" && optional {
			return "", nil
		}
		return p, ledger.CheckNewPassword(p)
	}

	hint := ""
	if optional {
		hint = " (leave empty to skip)"
	}
	for {
		fmt.Printf("Password for %s%s: ", username, hint)
		first, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return "", err
		}
		if len(first) == 0 && optional {
			return "", nil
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

func printLogin(m ledger.Member, token string) {
	if m.Username != "" {
		fmt.Printf("username   %s\n", m.Username)
	}
	fmt.Printf("api token  %s\n\n", token)
	if m.Username != "" {
		fmt.Println("Sign in at the web UI with the username and password.")
	}
	fmt.Println("The API token is for scripts and curl. Save it now: it is not shown again.")
}

// cmdDiscordRegister registers the slash commands. It needs no database.
func cmdDiscordRegister() error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	if cfg.DiscordAppID == "" || cfg.DiscordBotToken == "" {
		return errors.New("set DISCORD_APP_ID and DISCORD_BOT_TOKEN (Discord Developer Portal → your app)")
	}
	if err := discord.RegisterCommands(context.Background(), cfg.DiscordAppID, cfg.DiscordBotToken, cfg.DiscordGuildID); err != nil {
		return err
	}
	where := "globally (can take a while to appear)"
	if cfg.DiscordGuildID != "" {
		where = "in server " + cfg.DiscordGuildID
	}
	fmt.Printf("registered %d commands %s\n", len(discord.Commands), where)
	return nil
}
