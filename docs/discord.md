# Discord commands

Household members can add, check and delete entries from Discord. Discord sends each command to your server's `/webhooks/discord` endpoint over HTTPS, so no always-on bot process is needed: the same Go server handles it.

| Command | What it does | Who sees the reply |
| --- | --- | --- |
| `/add amount:12.50 category:Food note:Lunch` | Saves an expense. Add `type:Income` for income, `date:yesterday` or `date:2026-11-28` for another day. Categories autocomplete as you type. | Everyone in the channel |
| `/add` | Opens a form for the amount, category, note and date | Everyone, once saved |
| `/today` | Today's entries and totals | Everyone |
| `/month` or `/month month:2026-10` | Income, expense, balance and top categories | Everyone |
| `/delete` | Lists your 5 latest entries (an admin sees the household's) with Delete buttons, then asks to confirm, then offers Undo | Only you |
| `/undo` | Deletes your most recent entry, with an Undo button | Everyone |
| `/link code:XXXX-XXXX` | Links your Discord account to your household member | Only you |

Every button click is checked again on the server: people can only delete their own entries (admins: their household's), and nobody can touch another household.

## Set up

### 1. Create the Discord application

1. Open the [Discord Developer Portal](https://discord.com/developers/applications) and choose **New Application**.
2. On **General Information**, copy the **Application ID** and the **Public Key**.
3. On **Bot**, choose **Reset Token** and copy the token. It is only used to register the slash commands; the server never needs it.
4. On **Installation**, under **Guild Install**, keep the `applications.commands` scope. Open the **Install Link** and add the app to your household's server.
5. In Discord, turn on **Settings → Advanced → Developer Mode**, then right-click your server and choose **Copy Server ID**.

### 2. Configure

Add to `.env`:

```sh
DISCORD_PUBLIC_KEY=...   # step 2, turns on /webhooks/discord
DISCORD_APP_ID=...       # step 2
DISCORD_BOT_TOKEN=...    # step 3, keep secret
DISCORD_GUILD_ID=...     # step 5, makes commands appear instantly in your server
```

Register the commands:

```sh
go run ./cmd/hlctl discord-register
# with Docker: docker compose run --rm --entrypoint hlctl app discord-register
```

Without `DISCORD_GUILD_ID` the commands register for every server the app is in, which can take a while to show up.

### 3. Give Discord an HTTPS address

Discord can only call a public HTTPS URL.

- **Hosted** (see [deploy-cloudflare.md](deploy-cloudflare.md)): use `https://ledger.<your-domain>/webhooks/discord`.
- **Testing on your computer**: run `make dev`, then in another terminal `cloudflared tunnel --url http://localhost:8080`. It prints a temporary `https://<random>.trycloudflare.com` address (no account needed). The address changes each time.

In the Developer Portal, on **General Information**, set **Interactions Endpoint URL** to that address plus `/webhooks/discord`, and save. Discord checks the endpoint straight away, so the server must be running with `DISCORD_PUBLIC_KEY` set. If saving fails, check the server log and that the public key matches.

### 4. Link each person

Each member does this once:

1. Sign in to the web app, open the account button (your name, top right) and choose **Link Discord**.
2. Type the command it shows, like `/link code:ABCD-EFGH`, in your Discord server. The code works once, for 10 minutes.

Unlink from the same dialog.

## Notes

- Replies to `/add`, `/today`, `/month` and `/undo` are visible to the whole channel, so use a private channel for your household. Notes never ping anyone: `@everyone` in a note stays plain text.
- Discord waits up to 3 seconds for a reply. With D1 each command makes a few database calls, which normally takes well under a second.
