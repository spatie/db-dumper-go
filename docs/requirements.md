---
title: Requirements
weight: 2
---

Requires Go 1.27 or newer.

For dumping MySQL databases, `mysqldump` should be installed.

For dumping MariaDB databases, `mariadb-dump` should be installed.

For dumping PostgreSQL databases, `pg_dump` should be installed.

For dumping SQLite databases, `sqlite3` should be installed. Version 3.33 or newer is required for JSON table listing. The source database must already exist.

For dumping MongoDB databases, `mongodump` should be installed. MongoDB Database Tools 100.3.0 or newer is required for the protected password config file.

For compressing dump files, `gzip` or `bzip2` should be installed. Neither is required when compression is disabled. Custom compressors can use other executables.

Use dump tools compatible with your server version and selected flags. No PHP, Rust, SQL driver or database client Go dependency is required.
