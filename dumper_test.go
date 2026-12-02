package dbdumper_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	dbdumper "github.com/spatie/db-dumper-go"
)

func configured(database dbdumper.Database) *dbdumper.Dumper {
	d := dbdumper.New(database)
	d.DBName, d.UserName, d.Password = "app", "user", "secret"
	return d
}

func prepare(t *testing.T, d *dbdumper.Dumper) *dbdumper.Command {
	t.Helper()
	c, err := d.Prepare(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	return c
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDriverDefaultsAndCredentials(t *testing.T) {
	for _, driver := range []struct {
		db           dbdumper.Database
		binary, port string
	}{
		{dbdumper.MySQL, "mysqldump", "3306"}, {dbdumper.MariaDB, "mariadb-dump", "3306"},
		{dbdumper.PostgreSQL, "pg_dump", "5432"}, {dbdumper.MongoDB, "mongodump", "27017"},
	} {
		t.Run(string(driver.db), func(t *testing.T) {
			d := configured(driver.db)
			d.Host = "::1"
			d.Password = "s'ec\"ret\\:tab\t"
			c := prepare(t, d)
			if c.Program != driver.binary {
				t.Fatal(c.Program)
			}
			if strings.Contains(strings.Join(c.Args, " "), d.Password) {
				t.Fatal("password exposed in arguments")
			}
			if strings.Contains(fmt.Sprintf("%+v %#v %+v %#v", d, d, c, c), "secret") {
				t.Fatal("configuration logged")
			}
			var credentials string
			switch driver.db {
			case dbdumper.MySQL, dbdumper.MariaDB:
				credentials = strings.TrimPrefix(c.Args[0], "--defaults-extra-file=")
				want := "[client]\nuser=\"user\"\npassword=\"s'ec\\\"ret\\\\:tab\\t\"\nport=3306\nhost=\"::1\"\n"
				if got := read(t, credentials); got != want {
					t.Fatalf("credential escaping: %q", got)
				}
				if !reflect.DeepEqual(c.Args[1:], []string{"--skip-comments", "--extended-insert", "app"}) {
					t.Fatal(c.Args[1:])
				}
			case dbdumper.PostgreSQL:
				for _, env := range c.Environment {
					if strings.HasPrefix(env, "PGPASSFILE=") {
						credentials = strings.TrimPrefix(env, "PGPASSFILE=")
					}
				}
				if got := read(t, credentials); got != "\\:\\:1:5432:app:user:s'ec\"ret\\\\\\:tab\t\n" {
					t.Fatalf("pgpass: %q", got)
				}
				if !reflect.DeepEqual(c.Args, []string{"-w", "-U", "user", "-h", "::1", "-p", "5432"}) {
					t.Fatal(c.Args)
				}
			case dbdumper.MongoDB:
				credentials = c.Args[6]
				if !strings.Contains(read(t, credentials), `password: "s'ec\"ret\\:tab\t"`) {
					t.Fatal("MongoDB config escaping")
				}
				if !reflect.DeepEqual(c.Args[7:], []string{"--host", "[::1]:27017"}) {
					t.Fatal(c.Args[7:])
				}
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(credentials)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatal("credentials not private", err)
				}
			}
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(credentials); !os.IsNotExist(err) {
				t.Fatal("credentials left behind", err)
			}
		})
	}
}

func TestDatabaseURL(t *testing.T) {
	for _, tc := range []struct {
		url, db, host, user, password string
		port                          int
	}{
		{"mysql://a:p%40ss@[2001:db8::7]:3307/old?database=new&username=0&password=false", "new", "2001:db8::7", "0", "false", 3307},
		{"postgres://user:s%2Becret@db.test/app?host=other&port=5439", "app", "other", "user", "s+ecret", 5439},
		{"sqlite:///path/with%20spaces/db.sqlite", "/path/with spaces/db.sqlite", "localhost", "user", "secret", 3306},
		{"sqlite:relative%20db.sqlite", "relative db.sqlite", "localhost", "user", "secret", 3306},
		{"mysql://null:null@null/?database=null&port=null", "app", "localhost", "user", "secret", 3306},
	} {
		d := configured(dbdumper.MySQL)
		if err := d.SetDatabaseURL(tc.url); err != nil {
			t.Fatal(err)
		}
		if d.DBName != tc.db || d.Host != tc.host || d.UserName != tc.user || d.Password != tc.password || d.Port != tc.port {
			t.Fatalf("wrong URL components for %s", tc.url)
		}
	}
	for _, raw := range []string{"no scheme", "mysql://user:secret@host:bad/db", "mysql://user:secret@host/db?port=65536", "mysql://host/db?port=0", "mysql://host/db?password=%xx"} {
		d := configured(dbdumper.MySQL)
		before := *d
		err := d.SetDatabaseURL(raw)
		if !errors.Is(err, dbdumper.ErrInvalidURL) || !reflect.DeepEqual(before, *d) {
			t.Fatal("invalid URL changed configuration", err)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatal("URL leaked")
		}
	}
}

func TestMySQLOptionsAndDataExclusions(t *testing.T) {
	d := configured(dbdumper.MySQL)
	d.NoCreateTables, d.NoData, d.KeepComments, d.NoExtendedInserts = true, true, true, true
	d.SingleTransaction, d.SkipLockTables, d.NoColumnStatistics, d.Quick, d.IncludeRoutines = true, true, true, true, true
	d.Socket, d.DefaultCharacterSet, d.GTIDPurged = "/socket with spaces", "utf8mb4", "OFF"
	d.ExcludeTables, d.ExcludeTablesData = []string{"cache"}, []string{"logs"}
	d.ExtraOptions, d.ExtraOptionsAfterDBName = []string{"--databases", "other"}, []string{"--where=id > 7; $(not-a-shell)"}
	c := prepare(t, d)
	want := []string{"--no-create-info", "--no-data", "--skip-extended-insert", "--single-transaction", "--skip-lock-tables", "--column-statistics=0", "--quick", "--routines", "--socket=/socket with spaces", "--ignore-table=other.cache", "--default-character-set=utf8mb4", "--databases", "other", "--set-gtid-purged=OFF", "--where=id > 7; $(not-a-shell)"}
	if !reflect.DeepEqual(c.Args[1:], want) {
		t.Fatalf("got %q want %q", c.Args[1:], want)
	}
	if strings.Contains(read(t, strings.TrimPrefix(c.Args[0], "--defaults-extra-file=")), "host=") {
		t.Fatal("socket must replace host")
	}
	d = configured(dbdumper.MySQL)
	d.ExcludeTablesData = []string{"logs", "sessions"}
	c = prepare(t, d)
	if len(c.AdditionalArgs) != 2 {
		t.Fatal("expected schema, data and trigger passes")
	}
	if got := strings.Join(c.Args, " "); !strings.Contains(got, "--no-data --skip-triggers") {
		t.Fatal(got)
	}
	if got := strings.Join(c.AdditionalArgs[0], " "); !strings.Contains(got, "--ignore-table=app.logs --ignore-table=app.sessions --no-create-info --skip-triggers --skip-routines --skip-events --set-gtid-purged=OFF") {
		t.Fatal(got)
	}
	if got := strings.Join(c.AdditionalArgs[1], " "); !strings.Contains(got, "--no-create-info --no-data --skip-routines --skip-events --set-gtid-purged=OFF") || strings.Contains(got, "--skip-triggers") {
		t.Fatal(got)
	}
	d.NoCreateTables = true
	c = prepare(t, d)
	if len(c.AdditionalArgs) != 0 || !strings.Contains(strings.Join(c.Args, " "), "--ignore-table=app.logs") {
		t.Fatal("data-only pass")
	}
	d.Database = dbdumper.MariaDB
	c = prepare(t, d)
	if len(c.AdditionalArgs) != 0 || !strings.Contains(strings.Join(c.Args, " "), "--ignore-table-data=app.logs") {
		t.Fatal("MariaDB must use native exclusion")
	}
}

func TestPostgreSQLAndMongoOptions(t *testing.T) {
	t.Setenv("PGPASSWORD", "inherited secret")
	t.Setenv("PGSERVICE", "wrong service")
	d := configured(dbdumper.PostgreSQL)
	d.Socket, d.UseInserts, d.NoData = "/pg socket", true, true
	d.IncludeTables, d.ExtraOptions = []string{"one", "two space"}, []string{"--clean"}
	c := prepare(t, d)
	want := []string{"-w", "-U", "user", "-h", "/pg socket", "-p", "5432", "--inserts", "--schema-only", "--clean", "-t", "one", "-t", "two space"}
	if !reflect.DeepEqual(c.Args, want) {
		t.Fatal(c.Args)
	}
	for _, env := range c.Environment {
		if strings.HasPrefix(env, "PGPASSWORD=") || strings.HasPrefix(env, "PGSERVICE=") {
			t.Fatal("inherited credential override")
		}
	}
	d = configured(dbdumper.MongoDB)
	d.Collection, d.AuthenticationDatabase = "events", "admin"
	d.Password = ""
	c = prepare(t, d)
	want = []string{"--db", "app", "--archive", "--username", "user", "--host", "localhost", "--port", "27017", "--collection", "events", "--authenticationDatabase", "admin"}
	if !reflect.DeepEqual(c.Args, want) {
		t.Fatal(c.Args)
	}
}

func TestInvalidConfiguration(t *testing.T) {
	for name, change := range map[string]func(*dbdumper.Dumper){
		"missing database":      func(d *dbdumper.Dumper) { d.DBName = "" },
		"missing user":          func(d *dbdumper.Dumper) { d.UserName = "" },
		"bad port":              func(d *dbdumper.Dumper) { d.Port = 65536 },
		"unknown driver":        func(d *dbdumper.Dumper) { d.Database = "other" },
		"table conflict":        func(d *dbdumper.Dumper) { d.IncludeTables = []string{"one"}; d.ExcludeTables = []string{"two"} },
		"append compression":    func(d *dbdumper.Dumper) { d.Append = true; d.Compressor = dbdumper.GzipCompressor{} },
		"flag database":         func(d *dbdumper.Dumper) { d.DBName = "--all-databases" },
		"flag table":            func(d *dbdumper.Dumper) { d.IncludeTables = []string{"--all-databases"} },
		"missing databases arg": func(d *dbdumper.Dumper) { d.ExtraOptions = []string{"--databases"} },
		"XML exclusions":        func(d *dbdumper.Dumper) { d.ExtraOptions = []string{"--xml"}; d.ExcludeTablesData = []string{"logs"} },
		"credential NUL":        func(d *dbdumper.Dumper) { d.Password = "a\x00b" },
		"pgpass newline":        func(d *dbdumper.Dumper) { d.Database = dbdumper.PostgreSQL; d.Password = "a\nb" },
		"invalid SSL":           func(d *dbdumper.Dumper) { d.SSLFlag = "arbitrary" },
	} {
		t.Run(name, func(t *testing.T) {
			d := configured(dbdumper.MySQL)
			change(d)
			c, err := d.Prepare(context.Background())
			if c != nil {
				c.Close()
			}
			if !errors.Is(err, dbdumper.ErrInvalidConfig) {
				t.Fatal(err)
			}
		})
	}
	d := configured(dbdumper.MySQL)
	d.DBName = ""
	d.ExtraOptions = []string{"--all-databases"}
	prepare(t, d)
}

// The replacement executor still runs a real child process with the configured
// context, descriptors and environment. It works on all three CI platforms.
func fixture(mode string) func(*exec.Cmd) error {
	return func(cmd *exec.Cmd) error {
		args := append([]string{os.Args[0], "-test.run=^TestProcessHelper$", "--", mode}, cmd.Args[1:]...)
		cmd.Path, cmd.Args, cmd.Err = os.Args[0], args, nil
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		cmd.Env = append(cmd.Env, "DB_DUMPER_HELPER=1", "GORACE=atexit_sleep_ms=0")
		return cmd.Run()
	}
}

func TestProcessHelper(t *testing.T) {
	if os.Getenv("DB_DUMPER_HELPER") != "1" {
		return
	}
	i := 0
	for os.Args[i] != "--" {
		i++
	}
	mode := os.Args[i+1]
	switch mode {
	case "fail":
		fmt.Fprint(os.Stdout, "partial output")
		fmt.Fprint(os.Stderr, "secret diagnostics")
		os.Exit(23)
	case "empty":
		os.Exit(0)
	case "wait":
		time.Sleep(10 * time.Second)
	case "copy":
		io.Copy(os.Stdout, os.Stdin)
	case "sql":
		fmt.Fprint(os.Stdout, "CREATE TABLE things (id int\n) ENGINE=InnoDB AUTO_INCREMENT=37;\nINSERT INTO things VALUES (' AUTO_INCREMENT=99');\n")
	case "sandbox":
		fmt.Fprint(os.Stdout, "/*M!999999\\- enable the sandbox mode */\nCREATE TABLE things (id int);\n")
	case "large":
		fmt.Fprint(os.Stdout, strings.Repeat("x", 2<<20))
	}
	os.Exit(0)
}

type customCompressor struct{ mode string }

func (c customCompressor) Command() (string, []string) {
	return os.Args[0], []string{"-test.run=^TestProcessHelper$", "--", c.mode}
}
func (customCompressor) Extension() string { return "custom" }

func TestExecutionPublicationAndCustomization(t *testing.T) {
	t.Setenv("DB_DUMPER_HELPER", "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	for _, tc := range []struct {
		name, mode string
		compress   bool
		wantErr    error
	}{
		{"dump failure", "fail", false, nil}, {"empty dump", "empty", false, dbdumper.ErrEmptyDump},
		{"compressor failure", "sql", true, nil}, {"cancellation", "wait", false, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "dump.sql")
			write(t, path, "old backup")
			d := configured(dbdumper.MySQL)
			d.Run = fixture(tc.mode)
			if tc.name == "dump failure" {
				d.ExcludeTablesData = []string{"logs"}
				d.Run = func(cmd *exec.Cmd) error {
					if strings.Contains(strings.Join(cmd.Args, " "), "--no-create-info") {
						return fixture("fail")(cmd)
					}
					return fixture("sql")(cmd)
				}
			}
			if tc.compress {
				d.Compressor = customCompressor{"fail"}
				d.Run = func(cmd *exec.Cmd) error {
					if cmd.Path == os.Args[0] {
						return cmd.Run()
					}
					return fixture(tc.mode)(cmd)
				}
			}
			if tc.mode == "wait" {
				d.Timeout = 200 * time.Millisecond
			}
			err := d.DumpToFile(context.Background(), path)
			if err == nil {
				t.Fatal("expected failure")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatal(err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("stderr leaked")
			}
			if tc.mode == "fail" {
				var process *dbdumper.ProcessError
				var exit *exec.ExitError
				if !errors.As(err, &process) || !errors.As(err, &exit) || exit.ExitCode() != 23 {
					t.Fatal(err)
				}
			}
			if read(t, path) != "old backup" {
				t.Fatal("old backup destroyed")
			}
			files, _ := os.ReadDir(dir)
			if len(files) != 1 {
				t.Fatal("staging files leaked")
			}
		})
	}
	d := configured(dbdumper.MySQL)
	d.Run = fixture("sql")
	d.SkipAutoIncrement = true
	path := filepath.Join(t.TempDir(), "dump.sql")
	if err := d.DumpToFile(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE things (id int\n) ENGINE=InnoDB;\nINSERT INTO things VALUES (' AUTO_INCREMENT=99');\n"
	if got := read(t, path); got != want {
		t.Fatal(got)
	}
	d.Append = true
	if err := d.DumpToFile(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != want+want {
		t.Fatal("append")
	}
	d = configured(dbdumper.MariaDB)
	d.WithoutSandboxMode = true
	d.Run = fixture("sandbox")
	if err := d.DumpToFile(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != "CREATE TABLE things (id int);\n" {
		t.Fatal("sandbox filter")
	}
	d.Run = fixture("sql")
	if err := d.DumpToFile(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(read(t, path), "CREATE TABLE") {
		t.Fatal("removed unrelated first line")
	}
	d.Run = fixture("large")
	if err := d.DumpToFile(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if len(read(t, path)) != 2<<20 {
		t.Fatal("truncated large dump")
	}
	d.Compressor = customCompressor{"copy"}
	d.Run = func(cmd *exec.Cmd) error {
		if cmd.Path == os.Args[0] {
			return cmd.Run()
		}
		return fixture("sql")(cmd)
	}
	if err := d.DumpToFile(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(read(t, path), "CREATE TABLE") {
		t.Fatal("custom compressor not used")
	}
}

func ExampleDumper_SetDatabaseURL() {
	d := dbdumper.New(dbdumper.PostgreSQL)
	if err := d.SetDatabaseURL("postgres://user:password@[::1]:5433/app"); err != nil {
		panic(err)
	}
	fmt.Println(d.DBName, d.Host, d.Port)
	// Output: app ::1 5433
}

func TestCustomBinaryDirectoryAndCancellation(t *testing.T) {
	d := configured(dbdumper.MySQL)
	d.BinaryPath = "."
	c := prepare(t, d)
	want, err := filepath.Abs("mysqldump")
	if err != nil || c.Program != want {
		t.Fatal("relative binary directory", c.Program, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	path := filepath.Join(t.TempDir(), "cancelled.sql")
	if err := d.DumpToFile(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("cancelled dump created output")
	}
}
