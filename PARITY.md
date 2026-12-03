# PHP parity

This port follows [spatie/db-dumper](https://github.com/spatie/db-dumper) at `bf35e0b286ae458735acfec8e183be18ffaa98d1`, with [db-dumper-rust](https://github.com/spatie/db-dumper-rust) at `0fb2f3ff3bf340ec21c2dff5fd2000a6d3e3ea2c` as an implementation reference. PHP has no separate Markdown guide tree. Its README supplies the docs sections, order and examples. `docs/usage.md` preserves those usage headings, with Go examples and notes for deliberate differences.

## Drivers and defaults

Use `New(MySQL)`, `New(MariaDB)`, `New(PostgreSQL)`, `New(SQLite)` or `New(MongoDB)`. The default host is `localhost`. Ports are 3306, 3306, 5432 and 27017 respectively for network databases. SQLite uses an existing local file.

## Configuration mapping

Go exposes configuration fields instead of fluent setters. Boolean fields can be reset to false. Slice entries are literal names or arguments, not comma-separated lists or shell fragments. Configuration validation occurs in `Prepare` or `DumpToFile`, allowing callers to change a conflicting setting before execution.

| PHP | Go |
| --- | --- |
| `setDbName`, `getDbName` | `DBName` |
| `setUserName`, `setPassword` | `UserName`, `Password` |
| `setHost`, `getHost`, `setPort`, `setSocket` | `Host`, `Port`, `Socket` |
| `setDatabaseUrl` | `SetDatabaseURL(string) error` |
| `getDatabaseUrl` | Not stored, to avoid retaining another copy of credentials |
| `setTimeout` | `Timeout time.Duration`, or a context deadline |
| `setDumpBinaryPath` | `BinaryPath`, the directory containing the tool |
| `includeTables`, `excludeTables`, `excludeTablesData` | `IncludeTables`, `ExcludeTables`, `ExcludeTablesData` |
| `addExtraOption`, `addExtraOptionAfterDbName` | `ExtraOptions`, `ExtraOptionsAfterDBName` |
| `doNotCreateTables`, `doNotDumpData` | `NoCreateTables`, `NoData` |
| `useAppendMode` | `Append` |
| `useCompressor`, `getCompressorExtension` | `Compressor`, `Compressor.Extension()` when non-nil |
| `setSkipSsl`, `setSslFlag` | `SkipSSL`, `SSLFlag` |
| `skipComments`, `doNotSkipComments` | `KeepComments`, false skips comments |
| `useExtendedInserts`, `doNotUseExtendedInserts` | `NoExtendedInserts`, false enables extended inserts |
| `useSingleTransaction`, `doNotUseSingleTransaction` | `SingleTransaction` |
| `skipLockTables`, `doNotSkipLockTables` | `SkipLockTables` |
| `doNotUseColumnStatistics` | `NoColumnStatistics` |
| `useQuick`, `doNotUseQuick` | `Quick` |
| `setDefaultCharacterSet`, `setGtidPurged` | `DefaultCharacterSet`, `GTIDPurged` |
| `skipAutoIncrement`, `doNotSkipAutoIncrement` | `SkipAutoIncrement` |
| `includeRoutines` | `IncludeRoutines` |
| MariaDB `withoutSandboxMode` | `WithoutSandboxMode` |
| PostgreSQL `useInserts` | `UseInserts` |
| MongoDB `setCollection`, `setAuthenticationDatabase` | `Collection`, `AuthenticationDatabase` |
| SQLite `getDbTables` | `Tables(context.Context) ([]string, error)` |
| `getDumpCommand`, `getProcess` | `Prepare(context.Context) (*Command, error)` |
| `dumpToFile` | `DumpToFile(context.Context, string) error` |
| Temporary handle, credential generation and success-check helpers | Owned and run automatically by preparation and execution |

MySQL/MariaDB support their PHP-specific settings. PostgreSQL supports table selectors, schema/data selection, inserts and extra arguments. SQLite supports table selectors and `Tables`. MongoDB supports collection and authentication selection. Inherited settings that PHP ignores, such as SQLite schema/data flags or MongoDB table selectors, remain ineffective. MongoDB additionally accepts literal `ExtraOptions`.

## Customization

All configuration fields remain adjustable. `Compressor` is a replaceable interface with `Command() (string, []string)` and `Extension() string`. `GzipCompressor` and `Bzip2Compressor` supply defaults. `Run func(*exec.Cmd) error` replaces execution at every native process boundary, including discovery, compression and later MySQL passes. Consumers can define an interface with `DumpToFile(context.Context, string) error` to replace the whole dumper. There are no models, jobs or profiles in this standalone package.

## Deliberate differences

- Commands use literal argument vectors, never a shell. `--databases` and its database name are separate entries. Native options are trusted configuration, not a security sandbox.
- URL components and query overrides are strings. Literal `0` and `false` remain intact, empty and literal `null` leave existing settings unchanged, and invalid ports return `ErrInvalidURL`. Invalid URLs do not mutate the configuration. IPv6 URL hosts are unbracketed internally. MongoDB receives `[address]:port` because its native tool requires that form.
- Private credential files replace command-line passwords. MySQL values escape quotes, backslashes and control characters. PostgreSQL entries escape colons and backslashes and reject line breaks/NUL. Socket selection applies to both its host argument and credential entry. Inherited PostgreSQL password/service overrides are removed. MongoDB requires Database Tools 100.3.0+ for password config support.
- Invalid SSL flag overrides return an error rather than being ignored. Database names and MySQL/MariaDB include-table entries beginning with `-` are rejected rather than interpreted as flags.
- Oracle MySQL does not implement MariaDB's `--ignore-table-data`. Excluding table data uses schema, data and trigger passes. Only the data pass writes rows, then triggers are restored without firing on those rows. Later passes suppress duplicate routines/events and GTID settings. Metadata comes from separate connections, so avoid concurrent DDL. XML output is rejected with this fallback. MariaDB retains its native single-pass option.
- Dumps are staged beside the destination. Failures and empty output do not destroy an existing backup. Compression runs after a successful raw dump, and both statuses are checked. This needs extra disk space. Overwrite uses `os.Rename`, with platform-specific replacement guarantees. Existing permissions are not preserved. Append is not atomic or synchronized, and a copy failure can leave a partial append.
- SQLite opens an existing database read-only. Table discovery uses SQLite 3.33+ JSON output instead of a PHP extension. A transaction precedes `.dump` for a WAL snapshot. Excluding all tables emits an empty transaction. Source/output aliases, symlinks and device destinations are rejected. SQLite patterns reject line breaks and NUL.
- AUTO_INCREMENT removal only changes closing table-option lines, not row values. MariaDB sandbox removal only removes a leading sandbox directive, not an arbitrary first line. No `sed` or `tail` dependency is needed.
- Context cancellation and configured deadlines kill and reap direct child processes. Independently spawned descendants are not managed, and filesystem calls/final append copies cannot be interrupted midway. A whole-dump deadline includes preparation and all native passes. Prepared commands get a fresh execution timeout.
- Native stderr is discarded to avoid leaking credentials. Errors wrap process exit failures without dumping arguments or output. Custom executors own their own errors and cancellation behavior. `Dumper` and `Command` string formatting omits their configuration. Their fields can still be inspected explicitly, so callers must not log secrets.

Use trusted source, output and temporary directories. Checks do not protect against hostile concurrent replacement. On Unix new files are private mode 0600. Windows relies on the account's directory ACLs. Credentials remain ordinary Go strings in memory. See [processes and output](docs/processes-and-output.md) for resource ownership and errors.
