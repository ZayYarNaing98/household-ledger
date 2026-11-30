# Free hosting with Cloudflare

This guide publishes Household Ledger at a hostname like `ledger.example.com` for free, using:

- **Cloudflare D1** for the database (free plan),
- **Cloudflare Tunnel** to reach the app from the internet (free),
- **a machine you already have** that stays on: a home PC, an old laptop, a Raspberry Pi or a small server.

No port is opened on your router. `cloudflared` connects out to Cloudflare, and Cloudflare sends visitors to your app through that connection, with HTTPS and DDoS protection in front.

## Why not run it on Cloudflare itself?

The Go server cannot run on Cloudflare's free plan as it is:

| Option | Why it does not fit for free |
| --- | --- |
| Workers (free) | 10 ms CPU per request and a 3 MB size limit ([limits](https://developers.cloudflare.com/workers/platform/limits/)). Go only runs there through the experimental [workers-go](https://github.com/syumai/workers) WebAssembly library, and hashing a password safely takes longer than 10 ms. |
| Containers | Runs this Docker image unchanged, but needs the Workers Paid plan, from $5/month ([pricing](https://developers.cloudflare.com/containers/platform/pricing/)). |

If you later want no machine of your own, Containers is the simplest paid upgrade: the same image works there.

## What the free plan gives you

D1 free plan ([pricing](https://developers.cloudflare.com/d1/platform/pricing/), [limits](https://developers.cloudflare.com/d1/platform/limits/)): 5 million rows read and 100,000 rows written per day, 500 MB per database, 5 GB in total. A household app uses a tiny fraction of this. Daily limits reset at 00:00 UTC.

## You need

- A Cloudflare account and a domain added to it (the tunnel publishes a hostname on that domain).
- Docker on the always-on machine. Or Go, if you prefer to run the binary directly (see the end).

## 1. Create the D1 database

1. In the Cloudflare dashboard, open **Storage & databases → D1** and create a database named `household-ledger`. Copy its **database ID**.
2. Copy your **account ID** from the dashboard's account home page.
3. Open **My Profile → API Tokens → Create Token → Custom token**. Give it one permission: **Account → D1 → Edit**. Copy the token.

## 2. Create the tunnel

1. In the dashboard, open **Networking → Tunnels** and select **Create a tunnel**. Name it `household-ledger` and choose **Docker**.
2. Copy the token from the install command shown (the long `eyJ...` string). Do not run the command; Docker Compose will.
3. Add a **public hostname**: subdomain `ledger`, your domain, service **HTTP** and URL **`app:8080`**. `app` is the service name in `docker-compose.yml`.

See Cloudflare's [tunnel guide](https://developers.cloudflare.com/tunnel/get-started/) if the dashboard looks different.

## 3. Configure and start

On the always-on machine:

```sh
git clone https://github.com/ZayYarNaing98/household-ledger.git
cd household-ledger
cp .env.example .env
```

Edit `.env`:

```sh
STORE=d1
CF_ACCOUNT_ID=...          # step 1
CF_D1_DATABASE_ID=...      # step 1
CF_API_TOKEN=...           # step 1, D1 Edit only
TUNNEL_TOKEN=eyJ...        # step 2
```

Create the tables and your household, then start:

```sh
docker compose run --rm -it --entrypoint hlctl app init -name Home -admin Alex -timezone Asia/Yangon
docker compose up -d
```

`hlctl init` asks for a password. Open `https://ledger.<your-domain>` and sign in. Add family members with:

```sh
docker compose run --rm -it --entrypoint hlctl app add-member -household hh_... -name Sam
```

## Discord

To use the Discord commands, follow [discord.md](discord.md) and set the Interactions Endpoint URL to `https://ledger.<your-domain>/webhooks/discord`.

## Updating

```sh
git pull
docker compose up -d --build
```

New database migrations are applied by running any `hlctl` command, for example `docker compose run --rm --entrypoint hlctl app migrate`.

## Without Docker

Install Go and [cloudflared](https://developers.cloudflare.com/tunnel/get-started/), then:

```sh
make build
./bin/hlctl init -name Home -admin Alex          # uses .env via your shell: set -a; . ./.env; set +a
CLIENT_IP_HEADER=CF-Connecting-IP ./bin/server
cloudflared tunnel run --token eyJ...
```

In the tunnel's public hostname, use `localhost:8080` as the service URL. To keep both running after a reboot, install them as system services (`cloudflared service install <token>`, plus a systemd unit for `bin/server`).

## Security notes

- Keep `.env` private: it holds your D1 and tunnel tokens. It is git-ignored.
- Only set `CLIENT_IP_HEADER=CF-Connecting-IP` when all traffic comes through Cloudflare. Otherwise someone reaching the app directly could forge the header to dodge the sign-in limit.
- Session cookies are marked `Secure` automatically behind the tunnel, because Cloudflare sends `X-Forwarded-Proto: https`.
