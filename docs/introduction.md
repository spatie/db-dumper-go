---
title: Introduction
weight: 1
---

This package contains an easy to use dumper to dump a database using Go. Currently MySQL, MariaDB, PostgreSQL, SQLite and MongoDB are supported. Behind the scenes `mysqldump`, `mariadb-dump`, `pg_dump`, `sqlite3` and `mongodump` are used.

Here are simple examples of how to create a database dump with different drivers. Each example assumes a `context.Context` named `ctx` and imports `github.com/spatie/db-dumper-go` as `dbdumper`.

**MySQL**

```go
dumper := dbdumper.New(dbdumper.MySQL)
dumper.DBName = databaseName
dumper.UserName = userName
dumper.Password = password
err := dumper.DumpToFile(ctx, "dump.sql")
```

**MariaDB**

```go
dumper := dbdumper.New(dbdumper.MariaDB)
dumper.DBName = databaseName
dumper.UserName = userName
dumper.Password = password
err := dumper.DumpToFile(ctx, "dump.sql")
```

**PostgreSQL**

```go
dumper := dbdumper.New(dbdumper.PostgreSQL)
dumper.DBName = databaseName
dumper.UserName = userName
dumper.Password = password
err := dumper.DumpToFile(ctx, "dump.sql")
```

**SQLite**

```go
dumper := dbdumper.New(dbdumper.SQLite)
dumper.DBName = pathToDatabaseFile
err := dumper.DumpToFile(ctx, "dump.sql")
```

**MongoDB**

```go
dumper := dbdumper.New(dbdumper.MongoDB)
dumper.DBName = databaseName
dumper.UserName = userName
dumper.Password = password
err := dumper.DumpToFile(ctx, "dump.archive")
```

Check the returned error before using the dump. MongoDB writes a binary archive, not SQL. A `.gz` filename alone does not enable compression.

Start with [requirements](requirements.md) and [installation](installation-and-setup.md), then read [usage](usage.md).
