# Changelog

## v0.1.1

- Keep SQLite user tables such as `sqliteXrecords` in table discovery and dumps with exclusions. Only the literal reserved `sqlite_` prefix is excluded.
- Cover the fix with a real SQLite dump-and-restore regression test.

## v0.1.0

- First Go release with MySQL, MariaDB, PostgreSQL, SQLite and MongoDB dumpers.
- Configurable native options, table and table-data selection, database URLs, append mode and compression.
- Replaceable process execution and custom compressor implementations.
- Context cancellation, private credentials, staged publication and native dump-and-restore tests.

Future releases advance only the patch version, including when the API changes.
