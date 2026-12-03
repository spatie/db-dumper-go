---
title: Testing
weight: 90
---

Run `go test -race ./...` to execute the tests and examples. Run `go vet ./...` for static checks and `go mod tidy -diff` to check dependency metadata. Format code with `gofmt -w .`.

Run `staticcheck ./...` for additional Go diagnostics. Install it with `go install honnef.co/go/tools/cmd/staticcheck@latest`.

The portable suite checks command arguments, credentials, URL parsing, custom execution/compression, process failures, deadlines, empty/large output and preservation of old backups. SQLite tests dump and restore real tables with include/exclude selection and both compression formats when the executables are installed.

CI also starts disposable MySQL 8.4, MariaDB 11, PostgreSQL 17 and MongoDB 8 services and uses their actual dump and restore binaries. MySQL/MariaDB restore tests verify excluded table data, restored rows and triggers that must not fire while restoring data. These tests drop the `db_dumper_test` and `db_dumper_restored` fixture databases in the named containers. Never aim them at production.

To repeat the server tests locally, start disposable containers named `db-dumper-mysql`, `db-dumper-mariadb`, `db-dumper-postgres` and `db-dumper-mongo`, matching `.github/workflows/ci.yml`. Mount `/tmp:/tmp` so protected temporary credential files are available to container tools. Then run:

```sh
DB_DUMPER_NATIVE=1 go test -race -count=1 -v -run TestNative ./...
```
