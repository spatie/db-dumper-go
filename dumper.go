// Package dbdumper dumps databases using their native command-line tools.
package dbdumper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Database selects a native dump tool.
type Database string

const (
	MySQL      Database = "mysql"
	MariaDB    Database = "mariadb"
	PostgreSQL Database = "postgresql"
	SQLite     Database = "sqlite"
	MongoDB    Database = "mongodb"
)

var (
	ErrInvalidConfig = errors.New("dbdumper: invalid configuration")
	ErrInvalidURL    = errors.New("dbdumper: invalid database URL")
	ErrEmptyDump     = errors.New("dbdumper: empty dump")
)

// Dumper holds one database's configuration. Start with New for driver defaults.
// Configure it before use. Concurrent dumps are safe if configuration and custom
// implementations are not mutated and destinations differ.
type Dumper struct {
	Database                Database
	DBName                  string
	UserName                string
	Password                string
	Host                    string
	Port                    int
	Socket                  string
	Timeout                 time.Duration
	BinaryPath              string // Directory containing the native tool, empty searches PATH.
	IncludeTables           []string
	ExcludeTables           []string
	ExcludeTablesData       []string // MySQL and MariaDB only.
	ExtraOptions            []string // Each entry is one literal argument, never shell syntax.
	ExtraOptionsAfterDBName []string
	NoCreateTables          bool
	NoData                  bool
	Append                  bool // MySQL and MariaDB only, incompatible with compression.
	Compressor              Compressor
	SkipSSL                 bool
	SSLFlag                 string
	KeepComments            bool
	NoExtendedInserts       bool
	SingleTransaction       bool
	SkipLockTables          bool
	NoColumnStatistics      bool
	Quick                   bool
	DefaultCharacterSet     string
	GTIDPurged              string // Empty and AUTO both use the tool's default.
	SkipAutoIncrement       bool
	IncludeRoutines         bool
	WithoutSandboxMode      bool   // MariaDB only.
	UseInserts              bool   // PostgreSQL only.
	Collection              string // MongoDB only.
	AuthenticationDatabase  string // MongoDB only.
	// Run can customize process execution. The command already has context,
	// credentials, stdin and stdout attached. A replacement must wait for exit
	// and return any failure. Leave nil to use exec.Cmd.Run.
	Run func(*exec.Cmd) error
}

// New returns a dumper with the native driver's default host and port.
func New(database Database) *Dumper {
	d := &Dumper{Database: database, Host: "localhost"}
	switch database {
	case MySQL, MariaDB:
		d.Port = 3306
	case PostgreSQL:
		d.Port = 5432
	case MongoDB:
		d.Port = 27017
	}
	return d
}

// String omits credentials and user-supplied command options.
func (d Dumper) String() string   { return "dbdumper.Dumper(" + string(d.Database) + ")" }
func (d Dumper) GoString() string { return d.String() }

// SetDatabaseURL applies URL components followed by query overrides for host,
// port, database, username and password. Empty and literal null values are ignored.
// Invalid URLs leave the configuration unchanged and never appear in errors.
func (d *Dumper) SetDatabaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return ErrInvalidURL
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ErrInvalidURL
	}
	values := map[string]string{"host": u.Hostname(), "port": u.Port()}
	if u.User != nil {
		values["username"] = u.User.Username()
		values["password"], _ = u.User.Password()
	}
	if strings.Contains(u.Scheme, "sqlite") {
		values["database"] = u.Path
		if u.Opaque != "" {
			values["database"], err = url.PathUnescape(u.Opaque)
		}
	} else {
		values["database"] = strings.Trim(u.Path, "/")
	}
	if err != nil {
		return ErrInvalidURL
	}
	for _, key := range []string{"host", "port", "database", "username", "password"} {
		if query.Has(key) {
			values[key] = query.Get(key)
		}
	}
	next := *d
	for key, value := range values {
		if value == "" || value == "null" {
			continue
		}
		switch key {
		case "host":
			next.Host = value
		case "database":
			next.DBName = value
		case "username":
			next.UserName = value
		case "password":
			next.Password = value
		case "port":
			port, err := strconv.Atoi(value)
			if err != nil || port < 1 || port > 65535 {
				return ErrInvalidURL
			}
			next.Port = port
		}
	}
	*d = next
	return nil
}

// DumpToFile stages the complete dump and only publishes successful output.
// Timeout, if set, covers preparation, all dump passes and compression together.
func (d *Dumper) DumpToFile(ctx context.Context, path string) error {
	if d.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d.Timeout)
		defer cancel()
	}
	command, err := d.Prepare(ctx)
	if err != nil {
		return err
	}
	defer command.Close()
	return command.DumpToFile(ctx, path)
}

// Compressor supplies a shell-free program which reads stdin and writes stdout.
// The extension is informational and is never appended to a filename.
type Compressor interface {
	Command() (program string, args []string)
	Extension() string
}

type GzipCompressor struct{}

func (GzipCompressor) Command() (string, []string) { return "gzip", nil }
func (GzipCompressor) Extension() string           { return "gz" }

type Bzip2Compressor struct{}

func (Bzip2Compressor) Command() (string, []string) { return "bzip2", nil }
func (Bzip2Compressor) Extension() string           { return "bz2" }

// ProcessError omits arguments and diagnostics because they can contain secrets.
type ProcessError struct {
	Program string
	Err     error
}

func (e *ProcessError) Error() string {
	return fmt.Sprintf("dbdumper: %s failed: %v", e.Program, e.Err)
}
func (e *ProcessError) Unwrap() error { return e.Err }

func invalid(message string) error { return fmt.Errorf("%w: %s", ErrInvalidConfig, message) }

func (d *Dumper) mysql() bool { return d.Database == MySQL || d.Database == MariaDB }

func (d *Dumper) databaseOption() (string, bool) {
	for i, arg := range d.ExtraOptions {
		if arg == "--all-databases" {
			return d.DBName, true
		}
		if arg == "--databases" {
			if i+1 < len(d.ExtraOptions) {
				return d.ExtraOptions[i+1], true
			}
			return "", true
		}
		if value, ok := strings.CutPrefix(arg, "--databases="); ok {
			return value, true
		}
	}
	return d.DBName, false
}

func (d *Dumper) validate() error {
	switch d.Database {
	case MySQL, MariaDB, PostgreSQL, SQLite, MongoDB:
	default:
		return invalid("unknown database driver")
	}
	db, selected := d.databaseOption()
	if d.DBName == "" && !(d.mysql() && selected) {
		return invalid("DBName is required")
	}
	if d.Database != SQLite && (d.Host == "" || d.Port < 1 || d.Port > 65535) {
		return invalid("host and valid port are required")
	}
	if (d.mysql() || d.Database == PostgreSQL) && d.UserName == "" {
		return invalid("UserName is required")
	}
	if d.mysql() && selected && (db == "" || strings.HasPrefix(db, "-")) && !slices.Contains(d.ExtraOptions, "--all-databases") {
		return invalid("--databases requires a database argument")
	}
	if len(d.IncludeTables) > 0 && len(d.ExcludeTables) > 0 {
		return invalid("IncludeTables conflicts with ExcludeTables")
	}
	if d.Append && (!d.mysql() || d.Compressor != nil) {
		return invalid("append requires MySQL or MariaDB without compression")
	}
	if d.Timeout < 0 {
		return invalid("Timeout must not be negative")
	}
	if d.SSLFlag != "" && d.SSLFlag != "skip-ssl" && d.SSLFlag != "ssl-mode=DISABLED" && d.SSLFlag != "ssl-mode=PREFERRED" {
		return invalid("unsupported SSLFlag")
	}
	if d.mysql() {
		if strings.HasPrefix(db, "-") {
			return invalid("database names must not start with a dash")
		}
		for _, table := range d.IncludeTables {
			if strings.HasPrefix(table, "-") {
				return invalid("table names must not start with a dash")
			}
		}
		if strings.ContainsAny(d.UserName+d.Password+d.Host, "\x00") {
			return invalid("credentials cannot contain NUL")
		}
	}
	if d.Database == PostgreSQL && strings.ContainsAny(d.Host+d.Socket+d.DBName+d.UserName+d.Password, "\r\n\x00") {
		return invalid("PostgreSQL credentials cannot contain line breaks or NUL")
	}
	if d.Database == MySQL && len(d.ExcludeTablesData) > 0 && !d.NoData {
		for _, arg := range append(append([]string{}, d.ExtraOptions...), d.ExtraOptionsAfterDBName...) {
			if arg == "--xml" || arg == "-X" {
				return invalid("MySQL table-data exclusions require SQL output")
			}
		}
	}
	return nil
}

func (d *Dumper) run(ctx context.Context, program string, args, env []string, input io.Reader, output io.Writer) error {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdin, cmd.Stdout = input, output
	cmd.Env = env
	cmd.WaitDelay = time.Second
	run := d.Run
	if run == nil {
		run = (*exec.Cmd).Run
	}
	if err := run(cmd); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &ProcessError{Program: program, Err: err}
	}
	return ctx.Err()
}
