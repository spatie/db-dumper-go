package dbdumper_test

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	dbdumper "github.com/spatie/db-dumper-go"
)

// The native CI services mount the runner's /tmp so private credential files
// remain readable by the real database tools inside each disposable container.
func containerRunner(container string) func(*exec.Cmd) error {
	return func(cmd *exec.Cmd) error {
		args := []string{"docker", "exec", "-i"}
		for _, env := range cmd.Env {
			if strings.HasPrefix(env, "PGPASSFILE=") || strings.HasPrefix(env, "PGDATABASE=") {
				args = append(args, "--env", env)
			}
		}
		args = append(args, container, filepath.Base(cmd.Path))
		args = append(args, cmd.Args[1:]...)
		path, err := exec.LookPath("docker")
		if err != nil {
			return err
		}
		cmd.Path, cmd.Args, cmd.Err = path, args, nil
		return cmd.Run()
	}
}

func nativeCommand(t *testing.T, container, program, input string, args ...string) string {
	t.Helper()
	command := exec.Command("docker", append([]string{"exec", "-i", container, program}, args...)...)
	command.Stdin = strings.NewReader(input)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("native %s: %v: %s", program, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestNativeServers(t *testing.T) {
	if os.Getenv("DB_DUMPER_NATIVE") != "1" {
		t.Skip("set DB_DUMPER_NATIVE=1 with the CI database containers")
	}
	for _, tc := range []struct {
		driver            dbdumper.Database
		container, client string
	}{
		{dbdumper.MySQL, "db-dumper-mysql", "mysql"}, {dbdumper.MariaDB, "db-dumper-mariadb", "mariadb"},
	} {
		t.Run(string(tc.driver), func(t *testing.T) {
			sql := func(database, input string) string {
				args := []string{"-uroot", "-ptest-only", "-N", "-B"}
				if database != "" {
					args = append(args, database)
				}
				return nativeCommand(t, tc.container, tc.client, input, args...)
			}
			sql("", "DROP DATABASE IF EXISTS db_dumper_test; CREATE DATABASE db_dumper_test; DROP DATABASE IF EXISTS db_dumper_restored; CREATE DATABASE db_dumper_restored;")
			sql("db_dumper_test", "CREATE TABLE users (id INT PRIMARY KEY, name TEXT); CREATE TABLE logs (id INT); CREATE TRIGGER user_log AFTER INSERT ON users FOR EACH ROW INSERT INTO logs VALUES (NEW.id); INSERT INTO users VALUES (7,'Freek'),(19,'Other');")
			d := dbdumper.New(tc.driver)
			d.DBName, d.UserName, d.Password = "db_dumper_test", "root", "test-only"
			d.Run = containerRunner(tc.container)
			d.SingleTransaction, d.SkipLockTables = true, true
			d.ExcludeTablesData = []string{"logs"}
			path := filepath.Join(t.TempDir(), "dump.sql")
			if err := d.DumpToFile(context.Background(), path); err != nil {
				t.Fatal(err)
			}
			sql("db_dumper_restored", read(t, path))
			// mysql clients warn about CLI passwords, so take the last line only.
			last := func(s string) string { lines := strings.Split(s, "\n"); return lines[len(lines)-1] }
			if got := last(sql("db_dumper_restored", "SELECT GROUP_CONCAT(CONCAT(id, ':', name) ORDER BY id) FROM users;")); got != "7:Freek,19:Other" {
				t.Fatal(got)
			}
			if got := last(sql("db_dumper_restored", "SELECT COUNT(*) FROM logs;")); got != "0" {
				t.Fatalf("excluded rows or early trigger execution: %s", got)
			}
			sql("db_dumper_restored", "INSERT INTO users VALUES (29,'New');")
			if got := last(sql("db_dumper_restored", "SELECT COUNT(*) FROM logs;")); got != "1" {
				t.Fatalf("trigger not restored: %s", got)
			}
		})
	}
	t.Run("postgresql", func(t *testing.T) {
		psql := func(database, sql string) string {
			return nativeCommand(t, "db-dumper-postgres", "psql", sql, "-U", "postgres", "-d", database, "-v", "ON_ERROR_STOP=1", "-tA")
		}
		psql("postgres", "DROP DATABASE IF EXISTS db_dumper_test; CREATE DATABASE db_dumper_test; DROP DATABASE IF EXISTS db_dumper_restored; CREATE DATABASE db_dumper_restored;")
		psql("db_dumper_test", "CREATE TABLE users(id INT PRIMARY KEY,name TEXT); INSERT INTO users VALUES (7,'Freek'),(19,'Other'); CREATE TABLE logs(id INT); INSERT INTO logs VALUES (9);")
		d := dbdumper.New(dbdumper.PostgreSQL)
		d.DBName, d.UserName, d.Password = "db_dumper_test", "postgres", "test-only"
		d.Host = "127.0.0.1"
		d.ExcludeTables = []string{"logs"}
		d.UseInserts = true
		d.Run = containerRunner("db-dumper-postgres")
		path := filepath.Join(t.TempDir(), "dump.sql")
		if err := d.DumpToFile(context.Background(), path); err != nil {
			t.Fatal(err)
		}
		psql("db_dumper_restored", read(t, path))
		if got := psql("db_dumper_restored", "SELECT string_agg(id || ':' || name, ',' ORDER BY id) FROM users;"); got != "7:Freek,19:Other" {
			t.Fatal(got)
		}
		if got := psql("db_dumper_restored", "SELECT count(*) FROM pg_tables WHERE schemaname='public';"); got != "1" {
			t.Fatal(got)
		}
	})
	t.Run("mongodb", func(t *testing.T) {
		shell := func(script string) string {
			return nativeCommand(t, "db-dumper-mongo", "mongosh", "", "--quiet", "--eval", script)
		}
		shell(`db=db.getSiblingDB('db_dumper_test'); db.dropDatabase(); db.users.insertMany([{id:7,name:'Freek'},{id:19,name:'Other'}]); db.logs.insertOne({id:9}); db=db.getSiblingDB('db_dumper_restored'); db.dropDatabase();`)
		// Authentication exercises the password config, not only anonymous dumping.
		shell(`db=db.getSiblingDB('admin'); db.createUser({user:'dumper',pwd:'test-only',roles:[{role:'root',db:'admin'}]});`)
		d := dbdumper.New(dbdumper.MongoDB)
		d.DBName, d.UserName, d.Password = "db_dumper_test", "dumper", "test-only"
		d.AuthenticationDatabase, d.Collection = "admin", "users"
		d.Run = containerRunner("db-dumper-mongo")
		path := filepath.Join(t.TempDir(), "dump.archive")
		if err := d.DumpToFile(context.Background(), path); err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		cmd := exec.Command("docker", "exec", "-i", "db-dumper-mongo", "mongorestore", "--archive", "--nsFrom=db_dumper_test.*", "--nsTo=db_dumper_restored.*")
		cmd.Stdin = file
		cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
		if err = cmd.Run(); err != nil {
			t.Fatal(err)
		}
		if got := shell(`db=db.getSiblingDB('db_dumper_restored'); print(db.users.find({},{_id:0}).sort({id:1}).toArray().map(x=>x.id+':'+x.name).join(','));`); got != "7:Freek,19:Other" {
			t.Fatal(got)
		}
		if got := shell(`db=db.getSiblingDB('db_dumper_restored'); print(db.logs.countDocuments({}));`); got != "0" {
			t.Fatal(got)
		}
	})
}
