---
title: Usage
weight: 4
---

This is the simplest way to create a dump of a MySQL database:

```go
func dump(ctx context.Context, databaseName, userName, password string) error {
	dumper := dbdumper.New(dbdumper.MySQL)
	dumper.DBName = databaseName
	dumper.UserName = userName
	dumper.Password = password
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

If you're working with PostgreSQL just use `dbdumper.New(dbdumper.PostgreSQL)`. Most settings are available on both the MySQL and PostgreSQL dumpers.

If the `mysqldump` or `pg_dump` binary is installed in a non-default location, set `BinaryPath` to the directory containing it.

```go
func dumpWithCustomBinary(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.BinaryPath = "/custom/location"
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

If you need to change the host, set `Host`. The default is `localhost`.

```go
func dumpFromHost(ctx context.Context, dumper *dbdumper.Dumper, host string) error {
	dumper.Host = host
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

The examples below take an already configured dumper. Import `context` and `dbdumper "github.com/spatie/db-dumper-go"`.

### Handling AUTO_INCREMENT values in dumps

When creating a database dump, you might need to control the inclusion of AUTO_INCREMENT values.

#### Skipping AUTO_INCREMENT values

To omit the AUTO_INCREMENT table option in MySQL or MariaDB dumps, set `SkipAutoIncrement`.

```go
func dumpWithoutAutoIncrement(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.SkipAutoIncrement = true
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

### Including AUTO_INCREMENT values in the dump

By default, AUTO_INCREMENT values are included. Set `SkipAutoIncrement = false` to include them again after disabling them.

### Use a database URL

In some applications or environments, database credentials are provided as URLs instead of individual components. In this case, you can use `SetDatabaseURL`.

```go
func dumpURL(ctx context.Context, databaseURL string) error {
	dumper := dbdumper.New(dbdumper.MySQL)
	if err := dumper.SetDatabaseURL(databaseURL); err != nil {
		return err
	}
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

The package parses the URL and applies its components to the dumper. For example, `mysql://username:password@hostname:3306/dbname` connects to `hostname` on port `3306` and dumps `dbname` with `username` and `password`.

The URL does not change the driver selected by `New`.

### Dump specific tables

Use a slice of table names:

```go
func dumpTables(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.IncludeTables = []string{"table1", "table2", "table3"}
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

### Don't use column statistics with some old versions of MySQL

MySQL 8's dump tool can query column statistics that older servers do not have. To avoid this, set `NoColumnStatistics`.

```go
func dumpWithoutColumnStatistics(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.NoColumnStatistics = true
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

### Excluding tables from the dump

You can exclude tables from the dump using a slice:

```go
func dumpExceptTables(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.ExcludeTables = []string{"table1", "table2", "table3"}
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

You cannot combine `IncludeTables` and `ExcludeTables`. For MongoDB, use `Collection` to select a collection instead.

### Excluding table data from the dump

If you want to dump the structure of certain tables but not their data, for example log tables, use `ExcludeTablesData`. This works with both MySQL and MariaDB.

You can combine this with `ExcludeTables` to fully exclude some tables and only skip data for others:

```go
func dumpWithoutLogs(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.ExcludeTables = []string{"cache"}
	dumper.ExcludeTablesData = []string{"logs", "sessions"}
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

MySQL uses separate schema, data and trigger passes. Avoid schema changes while the dump runs. This requires SQL output and cannot be combined with `--xml`.

### Including routines in the dump

To include stored procedures and functions in your MySQL or MariaDB dump, set `IncludeRoutines`.

```go
func dumpWithRoutines(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.IncludeRoutines = true
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

### Do not write CREATE TABLE statements that create each dumped table

You can use `NoCreateTables` to prevent writing create statements.

```go
func dumpWithoutCreateStatements(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.NoCreateTables = true
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

### Do not write row data

You can use `NoData` to prevent writing row data.

```go
func dumpWithoutData(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.NoData = true
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

These schema and data settings work with MySQL, MariaDB and PostgreSQL, not SQLite or MongoDB.

### Append instead of overwriting a dump file

You can use `Append` with MySQL or MariaDB to append to the file instead of overwriting it. This is useful for two-step dumps when you want to dump the whole schema but only some of the data.

```go
func appendDump(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.Append = true
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

Append cannot be combined with compression.

### Adding extra options

If you want to add an arbitrary option to the dump command, use `ExtraOptions`. Each slice entry is one command-line argument, not a shell command.

```go
func dumpAsXML(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.ExtraOptions = []string{"--xml"}
	return dumper.DumpToFile(ctx, "dump.xml")
}
```

With MySQL, you can set the database name using `--databases`. This is useful with the `--add-drop-database` option.

```go
func dumpWithDatabaseStatements(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.ExtraOptions = []string{"--databases", "dbname", "--add-drop-database"}
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

You can also use `[]string{"--all-databases"}` for a full backup of all databases on the MySQL connection. These options override `DBName` for the dump. Only use trusted extra options.

### Using compression

If you want the output file to be compressed, you can use a compressor. There are two compressors out of the box:

- `dbdumper.GzipCompressor{}` compresses with `gzip`. Make sure `gzip` is installed.
- `dbdumper.Bzip2Compressor{}` compresses with `bzip2`. Make sure `bzip2` is installed.

```go
func dumpCompressed(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.Compressor = dbdumper.GzipCompressor{}
	return dumper.DumpToFile(ctx, "dump.sql.gz")
}
```

The filename extension is not added automatically.

### Creating your own compressor

You can create your own compressor by implementing the `Compressor` interface:

```go
type Compressor interface {
	Command() (program string, args []string)
	Extension() string
}
```

`Command` returns the program and arguments that the database dump will be piped to. Here's a compressor that uses gzip's highest compression level.

```go
type BestGzip struct{}

func (BestGzip) Command() (string, []string) { return "gzip", []string{"-9"} }
func (BestGzip) Extension() string           { return "gz" }

func dumpWithBestGzip(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.Compressor = BestGzip{}
	return dumper.DumpToFile(ctx, "dump.sql.gz")
}
```

See [processes and output](processes-and-output.md) for preparing commands and customizing process execution.
