# Dump the contents of a database

[![Latest version](https://img.shields.io/github/v/release/spatie/db-dumper-go?style=flat-square)](https://github.com/spatie/db-dumper-go/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/spatie/db-dumper-go/ci.yml?branch=main&style=flat-square)](https://github.com/spatie/db-dumper-go/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/spatie/db-dumper-go.svg)](https://pkg.go.dev/github.com/spatie/db-dumper-go)

Dump MySQL, MariaDB, PostgreSQL, SQLite and MongoDB databases using Go. Behind the scenes `mysqldump`, `mariadb-dump`, `pg_dump`, `sqlite3` and `mongodump` are used.

```go
func dump(ctx context.Context, password string) error {
    dumper := dbdumper.New(dbdumper.MySQL)
    dumper.DBName = "app"
    dumper.UserName = "user"
    dumper.Password = password
    return dumper.DumpToFile(ctx, "dump.sql")
}
```

## Support us

[<img src="https://spatie.be/github-ad-image/db-dumper-go.jpg" alt="Support Spatie's open source work" width="419px" />](https://spatie.be/github-ad-click/db-dumper-go)

We invest a lot of resources into creating [best in class open source packages](https://spatie.be/open-source). You can support us by [buying one of our paid products](https://spatie.be/open-source/support-us).

We highly appreciate you sending us a postcard from your hometown, mentioning which of our package(s) you are using. You'll find our address on [our contact page](https://spatie.be/about-us). We publish all received postcards on [our virtual postcard wall](https://spatie.be/open-source/postcards).

## Documentation

All documentation is available [on our documentation site](https://spatie.be/docs/db-dumper-go/v1/introduction) and in [docs](docs/introduction.md).

Requires Go 1.27 or newer and the native tool for your database. Install the package with:

```sh
go get github.com/spatie/db-dumper-go@v0.1.1
```

Import `github.com/spatie/db-dumper-go` as `dbdumper`. Use `dbdumper.MariaDB`, `dbdumper.PostgreSQL`, `dbdumper.SQLite` or `dbdumper.MongoDB` to select another driver. See [usage](docs/usage.md) for all configuration options, custom compressors and examples, and [PHP parity](PARITY.md) for deliberate differences.

SQLite table discovery excludes only the reserved `sqlite_` prefix. User tables such as `sqliteXrecords` remain available when applying table exclusions.

## Testing

```sh
go test -race ./...
```

## Changelog

Please see [CHANGELOG](CHANGELOG.md) for more information on what has changed recently.

## Contributing

Please see [CONTRIBUTING](CONTRIBUTING.md) for details. Coding agents should read [AGENTS.md](AGENTS.md) and load the relevant skills in `.agents/skills/`.

## Security Vulnerabilities

Please review [our security policy](SECURITY.md) on how to report security vulnerabilities.

## Credits

- [Freek Van der Herten](https://github.com/freekmurze)
- [All Contributors](https://github.com/spatie/db-dumper-go/graphs/contributors)

Initial PostgreSQL support was contributed by [Adriano Machado](https://github.com/ammachado). SQLite support was contributed by [Peter Matseykanets](https://github.com/pmatseykanets).

## License

The MIT License (MIT). Please see [License File](LICENSE.md) for more information.
