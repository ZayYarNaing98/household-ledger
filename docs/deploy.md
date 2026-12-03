# Hosting with Docker Compose

This guide runs Household Ledger and its PostgreSQL database on a machine you already have that stays on: a home PC, an old laptop, a Raspberry Pi or a server. You need Docker, or Go if you prefer to run the binary directly (see [Without Docker](#without-docker)).

## Configure and start

```sh
git clone https://github.com/ZayYarNaing98/household-ledger.git
cd household-ledger
cp .env.example .env
```

Edit `.env`:

```sh
POSTGRES_PASSWORD=...      # make one up: openssl rand -hex 24
```

Compose sets `STORE` and `DATABASE_URL` itself. PostgreSQL only reads `POSTGRES_PASSWORD` on its first start, so changing it in `.env` later does not change the database.

Create the tables and your household, then start:

```sh
docker compose run --rm -it --entrypoint hlctl app init -name Home -admin Alex -timezone Asia/Yangon
docker compose up -d
```

`hlctl init` asks for a password. Open `http://localhost:8080` and sign in. To use another port, set `PORT` in `.env`. Add family members with:

```sh
docker compose run --rm -it --entrypoint hlctl app add-member -household hh_... -name Sam
```

## Access from other devices

By default only the machine itself can open the app.

**On your home network:** set `BIND_ADDR=0.0.0.0` in `.env`, run `docker compose up -d`, and open `http://<machine's IP>:8080` on the other device. This is plain HTTP, so passwords are not encrypted on the way. Use it only on a network you trust, and don't forward the port on your router.

**From the internet:** keep `BIND_ADDR=127.0.0.1` and put a reverse proxy with HTTPS in front, such as nginx or Caddy, on the same machine. The proxy must:

- pass requests to `http://127.0.0.1:8080` and keep the original `Host` header,
- set `X-Forwarded-Proto` to `https`, so session cookies are marked `Secure`,
- set a header with the visitor's IP, replacing any value the visitor sent. Put its name in `CLIENT_IP_HEADER` in `.env`, so failed sign-ins are limited per visitor.

For nginx, with `CLIENT_IP_HEADER=X-Real-IP`:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

## Starting and stopping

```sh
make up      # start, or stop if it is running
```

Stopping keeps the data. In scripts, use `docker compose up -d --build` and `docker compose down`, which always do the same thing.

## Updating

```sh
git pull
docker compose up -d --build
```

New database migrations are applied when the app starts.

## Backups

The data lives in the `db-data` Docker volume on your machine, and nothing else keeps a copy. `docker compose down` keeps the volume; `docker compose down -v` **deletes it**.

```sh
# Back up. Copy the file to another machine too.
docker compose exec -T db pg_dump -U ledger -Fc ledger > ledger.dump

# Restore, replacing what is in the database now.
docker compose stop app
docker compose exec -T db pg_restore -U ledger -d ledger --clean --if-exists < ledger.dump
docker compose start app
```

## Without Docker

Install Go and PostgreSQL, create a database, and set `STORE=postgres` and `DATABASE_URL` in `.env`. Then:

```sh
make build
set -a; . ./.env; set +a                         # load .env into this shell
./bin/hlctl init -name Home -admin Alex
./bin/server
```

To keep it running after a reboot, add a systemd unit for `bin/server`. Unlike Compose, the binary listens on every network interface, so use a firewall if other devices should not reach it.

## Security notes

- Keep `.env` private: it holds your database password. It is git-ignored.
- Leave `CLIENT_IP_HEADER` empty unless all traffic comes through a proxy that always overwrites that header. Otherwise visitors could forge it to dodge the sign-in limit.
- PostgreSQL's port is not published; only the app's container can reach it.
