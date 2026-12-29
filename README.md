# Stroodle

A small, self-hosted application for collecting day preferences and planning
one shift per day. Employees use personal links; a manager opens months,
reviews preferences and assigns shifts.

## Run

Requires Go 1.25 or newer. Set a long admin password and start the server:

```sh
ADMIN_PASSWORD='a-long-random-password' go run .
```

In Windows CMD, use the same window for both commands:

```cmd
set "ADMIN_PASSWORD=a-long-random-password"
go run .
```

Open `http://127.0.0.1:8080/admin.html` and sign in as `admin`. There is
**no rate limiting on admin Basic authentication**: use a long password and
consider limiting access or requests at the reverse proxy.

Configuration:

| Variable | Default | Description |
| --- | --- | --- |
| `ADMIN_PASSWORD` | required | Password for the `admin` user |
| `ADDR` | `127.0.0.1:8080` | HTTP listen address |
| `DB` | `stroodle.db` | SQLite database file |

TLS is handled by a reverse proxy. Do not expose the unencrypted server
directly to the internet. Back up the database, and treat it and employee
links as sensitive. Regenerate a link if it leaks.

## Docker and Caddy

Create the external network once with `docker network create proxy-net`, set
`ADMIN_PASSWORD` in the environment, then run `docker compose up -d`. The
example Compose configuration exposes the app only to containers on
`proxy-net`; attach Caddy to the same network and proxy to `stroodle:8080`.
Configure Caddy with your domain and HTTPS. The named volume stores the
database in `/data`; ensure a bind-mounted replacement is writable by UID
10001. The container runs as a non-root user.

## Workflow

1. Add employees and share their personal links privately.
2. Create a month in draft and disable days that need no cover.
3. Open it for voting, then close it for planning.
4. Assign shifts in the overview and save. Export the month as CSV when needed.

Reopening a month retains saved assignments. A closed month can be edited
and saved again. Browser language selects Czech or English.

## Development

```sh
go test ./...
go vet ./...
```
