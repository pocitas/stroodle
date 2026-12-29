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

Open `http://127.0.0.1:8080/admin.html` and sign in as `admin`. The app has
**no rate limiting on admin Basic authentication**: use a long password and
limit requests at the reverse proxy (see [Rate limiting](#rate-limiting)).

Configuration:

| Variable | Default | Description |
| --- | --- | --- |
| `ADMIN_PASSWORD` | required | Password for the `admin` user |
| `ADDR` | `127.0.0.1:8080` | HTTP listen address |
| `DB` | `stroodle.db` | SQLite database file |

TLS is handled by a reverse proxy. Do not expose the unencrypted server
directly to the internet. Back up the database, and treat it and employee
links as sensitive. Invalidate a link if it leaks.

## Docker and Caddy

Create the external network once with `docker network create proxy-net`, set
`ADMIN_PASSWORD` in the environment, then run `docker compose up -d`. The
example Compose configuration exposes the app only to containers on
`proxy-net`; attach Caddy to the same network and proxy to `stroodle:8080`.
Configure Caddy with your domain and HTTPS. The named volume stores the
database in `/data`; ensure a bind-mounted replacement is writable by UID
10001. The container runs as a non-root user.

### Rate limiting

Caddy needs the third-party
[caddy-ratelimit](https://github.com/mholt/caddy-ratelimit) module, so build it
with `xcaddy build --with github.com/mholt/caddy-ratelimit`. These limits per
client IP leave room for about 20 users behind one shared address:

```caddyfile
shifts.example.com {
	rate_limit {
		zone api {
			match {
				path /api/*
			}
			key {remote_host}
			events 600
			window 1m
		}
		zone admin {
			match {
				path /admin.html /api/admin/*
			}
			key {remote_host}
			events 120
			window 1m
		}
	}
	reverse_proxy stroodle:8080
}
```

An IP over a limit gets `429 Too Many Requests` until its request rate drops.
This is a temporary block, not a ban.

## Workflow

1. Add employees (Employees tab) and share their personal links privately.
2. Create a month (Planning tab) in draft and disable days that need no cover.
3. Open it for voting, then close it for planning.
4. Assign shifts in the table; every click is saved immediately. Export the
   month as CSV when needed.

Reopening a month retains saved assignments. Browser language selects Czech
or English.

Deleting only marks data as deleted. A deleted month is hidden from employees,
listed last for the admin and can be restored. A deleted employee disappears
from all lists and loses access, but past votes and assignments are kept; the
stored name gets a `(deleted #id)` suffix.

## Public holidays

Holidays are highlighted like weekends. They are defined in
[web/holidays.json](web/holidays.json), which ships with Czech holidays for 2026
and 2027. The file is embedded into the binary, so a change needs a rebuild:

1. Edit the file. Add each new year as its own list of `YYYY-MM-DD` dates:

   ```json
   {
     "2027": ["2027-01-01", "2027-03-26"],
     "2028": ["2028-01-01"]
   }
   ```

2. Run `go test ./...` to check the format and that each date is under its year.
3. Rebuild and restart: stop and start `go run .`, or run
   `docker compose up -d --build` with Docker.
4. Reload the page in the browser.

## Development

```sh
go test ./...
go vet ./...
```
