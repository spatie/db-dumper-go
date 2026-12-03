package dbdumper_test

import (
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	dbdumper "github.com/spatie/db-dumper-go"
)

func sqlite(t *testing.T, path, sql string) string {
	t.Helper()
	cmd := exec.Command("sqlite3", "-bail", path)
	cmd.Stdin = strings.NewReader(sql)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3: %v: %s", err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestNativeSQLite(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source with spaces.sqlite")
	sqlite(t, source, `PRAGMA journal_mode=WAL;
CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO users VALUES (7,'Freek'),(19,'Other');
CREATE TABLE logs (message TEXT);
INSERT INTO logs VALUES ('excluded');
CREATE TABLE "odd 'quote" (id INTEGER);
INSERT INTO "odd 'quote" VALUES (31);`)
	d := dbdumper.New(dbdumper.SQLite)
	d.DBName = source
	tables, err := d.Tables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tables, []string{"logs", "odd 'quote", "users"}) {
		t.Fatal(tables)
	}
	for _, tc := range []struct {
		name             string
		include, exclude []string
		compressor       dbdumper.Compressor
		want             string
	}{
		{"all", nil, nil, nil, "logs,odd 'quote,users"},
		{"included", []string{"users"}, nil, nil, "users"},
		{"excluded", nil, []string{"logs"}, nil, "odd 'quote,users"},
		{"all excluded", nil, tables, nil, ""},
		{"quote", []string{"odd 'quote"}, nil, nil, "odd 'quote"},
		{"gzip", nil, []string{"logs"}, dbdumper.GzipCompressor{}, "odd 'quote,users"},
		{"bzip2", []string{"users"}, nil, dbdumper.Bzip2Compressor{}, "users"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.compressor != nil {
				program, _ := tc.compressor.Command()
				if _, err := exec.LookPath(program); err != nil {
					t.Skip(program + " not installed")
				}
			}
			d.IncludeTables, d.ExcludeTables, d.Compressor = tc.include, tc.exclude, tc.compressor
			output := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "-")+".dump")
			if err := d.DumpToFile(context.Background(), output); err != nil {
				t.Fatal(err)
			}
			data := []byte(read(t, output))
			var reader io.Reader = bytes.NewReader(data)
			if tc.name == "gzip" {
				gz, err := gzip.NewReader(reader)
				if err != nil {
					t.Fatal(err)
				}
				defer gz.Close()
				reader = gz
			}
			if tc.name == "bzip2" {
				reader = bzip2.NewReader(reader)
			}
			data, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			restored := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "-")+".restored")
			sqlite(t, restored, string(data))
			if got := sqlite(t, restored, "SELECT group_concat(name, ',') FROM (SELECT name FROM sqlite_master WHERE type='table' ORDER BY name);"); got != tc.want {
				t.Fatalf("tables %q want %q", got, tc.want)
			}
			if strings.Contains(tc.want, "users") {
				if got := sqlite(t, restored, "SELECT group_concat(id || ':' || name, ',') FROM (SELECT * FROM users ORDER BY id);"); got != "7:Freek,19:Other" {
					t.Fatal(got)
				}
			}
		})
	}
	d.IncludeTables, d.ExcludeTables, d.Compressor = nil, nil, nil
	if err := d.DumpToFile(context.Background(), source); err == nil {
		t.Fatal("source overwritten")
	}
	alias := filepath.Join(dir, "alias.sqlite")
	if err := os.Link(source, alias); err == nil {
		if err = d.DumpToFile(context.Background(), alias); err == nil {
			t.Fatal("hardlink source overwritten")
		}
	}
	d.DBName = filepath.Join(dir, "missing.sqlite")
	if err := d.DumpToFile(context.Background(), filepath.Join(dir, "missing.sql")); err == nil {
		t.Fatal("missing source accepted")
	}
	if _, err := os.Stat(d.DBName); !os.IsNotExist(err) {
		t.Fatal("created missing database")
	}
}

type snapshotWriter struct {
	io.Writer
	ctx            context.Context
	ready, proceed chan struct{}
	written        int
}

func (w *snapshotWriter) Write(data []byte) (int, error) {
	n, err := w.Writer.Write(data)
	w.written += n
	if w.ready != nil && w.written > 32768 {
		close(w.ready)
		w.ready = nil
		select {
		case <-w.proceed:
		case <-w.ctx.Done():
			return n, w.ctx.Err()
		}
	}
	return n, err
}

func TestNativeSQLiteWALSnapshot(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	dir := t.TempDir()
	source, output := filepath.Join(dir, "live.sqlite"), filepath.Join(dir, "dump.sql")
	sqlite(t, source, "PRAGMA journal_mode=WAL; CREATE TABLE items(payload TEXT); WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<5000) INSERT INTO items SELECT hex(randomblob(64)) FROM n;")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ready, proceed := make(chan struct{}), make(chan struct{})
	d := dbdumper.New(dbdumper.SQLite)
	d.DBName = source
	d.Run = func(cmd *exec.Cmd) error {
		cmd.Stdout = &snapshotWriter{Writer: cmd.Stdout, ctx: ctx, ready: ready, proceed: proceed}
		return cmd.Run()
	}
	finished := make(chan error, 1)
	go func() { finished <- d.DumpToFile(ctx, output) }()
	select {
	case <-ready:
	case err := <-finished:
		t.Fatalf("dump ended before snapshot gate: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// A separate connection can write while the dump holds its read snapshot.
	cmd := exec.CommandContext(ctx, "sqlite3", "-bail", source, "PRAGMA busy_timeout=0; INSERT INTO items VALUES ('written during dump');")
	result, writeErr := cmd.CombinedOutput()
	close(proceed)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if writeErr != nil {
		t.Fatalf("concurrent writer blocked: %v: %s", writeErr, result)
	}
	restored := filepath.Join(dir, "restored.sqlite")
	sqlite(t, restored, read(t, output))
	if got := sqlite(t, restored, "SELECT count(*) FROM items;"); got != "5000" {
		t.Fatal("inconsistent snapshot", got)
	}
	if got := sqlite(t, source, "SELECT count(*) FROM items;"); got != "5001" {
		t.Fatal("writer missing", got)
	}
}

func TestNativeSQLiteExclusionsKeepSimilarlyNamedUserTables(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.sqlite")
	sqlite(t, source, "CREATE TABLE sqliteXrecords (id INTEGER PRIMARY KEY AUTOINCREMENT); INSERT INTO sqliteXrecords DEFAULT VALUES; CREATE TABLE logs (message TEXT);")
	d := dbdumper.New(dbdumper.SQLite)
	d.DBName = source
	tables, err := d.Tables(t.Context())
	if err != nil || !reflect.DeepEqual(tables, []string{"logs", "sqliteXrecords"}) {
		t.Fatalf("user tables = %v, %v", tables, err)
	}
	d.ExcludeTables = []string{"logs"}
	output := filepath.Join(dir, "dump.sql")
	if err := d.DumpToFile(t.Context(), output); err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(dir, "restored.sqlite")
	sqlite(t, restored, read(t, output))
	if got := sqlite(t, restored, "SELECT id FROM sqliteXrecords;"); got != "1" {
		t.Fatalf("user data lost: %s", got)
	}
}
