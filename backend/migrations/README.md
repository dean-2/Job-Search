# Database migrations

Add paired, numbered up and down SQL migrations here as each domain is introduced. SQL files are embedded in the server binary and applied on startup under a PostgreSQL advisory lock managed by golang-migrate.
