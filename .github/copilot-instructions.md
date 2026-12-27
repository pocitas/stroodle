## Stack
- Server: current stable Go, standard library net/http with method and path routing. No web framework, no ORM.
- Database: SQLite via modernc.org/sqlite (no cgo), schema created at startup.
- Client: plain HTML, CSS and ES modules. VanJS for reactivity, vendored in web/vendor/ with its license.
- No Node, npm, bundler, transpiler or CDN. web/ is embedded with go:embed and served as is.

## Principles
- Simplest solution that works; easy to extend by hand.
- Few files, few dependencies, no speculative abstractions.
- Ask before adding a dependency.
