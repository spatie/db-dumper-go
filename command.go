package dbdumper

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Command is a prepared dump owning private temporary credential files.
// Close it after use. Arguments and environment may contain user-supplied secrets.
// Do not mutate exported command fields during execution.
type Command struct {
	Program        string
	Args           []string
	AdditionalArgs [][]string
	Environment    []string
	Stdin          string
	config         Dumper
	credentials    string
}

func (c Command) String() string   { return "dbdumper.Command(" + string(c.config.Database) + ")" }
func (c Command) GoString() string { return c.String() }

// Close deletes the credential file. A closed command must not be executed again.
func (c *Command) Close() error {
	if c.credentials == "" {
		return nil
	}
	err := os.Remove(c.credentials)
	if err == nil || os.IsNotExist(err) {
		c.credentials = ""
		return nil
	}
	return err
}

// Prepare validates configuration and builds literal arguments, never a shell string.
// SQLite exclusions query the source database during preparation.
func (d *Dumper) Prepare(ctx context.Context) (_ *Command, err error) {
	if err = d.validate(); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	program := map[Database]string{MySQL: "mysqldump", MariaDB: "mariadb-dump", PostgreSQL: "pg_dump", SQLite: "sqlite3", MongoDB: "mongodump"}[d.Database]
	program, err = d.binary(program)
	if err != nil {
		return nil, err
	}
	c := &Command{Program: program, config: *d}
	defer func() {
		if err != nil {
			c.Close()
		}
	}()
	credentialFile := func(contents string) error {
		file, err := os.CreateTemp("", "db-dumper-credentials-*")
		if err != nil {
			return err
		}
		c.credentials = file.Name()
		_, err = file.WriteString(contents)
		closeErr := file.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	add := func(enabled bool, arg string) {
		if enabled {
			c.Args = append(c.Args, arg)
		}
	}
	switch d.Database {
	case MySQL, MariaDB:
		escape := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")
		contents := fmt.Sprintf("[client]\nuser=\"%s\"\npassword=\"%s\"\nport=%d\n", escape.Replace(d.UserName), escape.Replace(d.Password), d.Port)
		if d.Socket == "" {
			contents += "host=\"" + escape.Replace(d.Host) + "\"\n"
		}
		if d.SkipSSL {
			flag := d.SSLFlag
			if flag == "" {
				if d.Database == MariaDB {
					flag = "skip-ssl"
				} else {
					flag = "ssl-mode=DISABLED"
				}
			}
			contents += flag + "\n"
		}
		if err = credentialFile(contents); err != nil {
			return nil, err
		}
		c.Args = []string{"--defaults-extra-file=" + c.credentials}
		add(d.NoCreateTables, "--no-create-info")
		add(d.NoData, "--no-data")
		add(!d.KeepComments, "--skip-comments")
		if d.NoExtendedInserts {
			add(true, "--skip-extended-insert")
		} else {
			add(true, "--extended-insert")
		}
		add(d.SingleTransaction, "--single-transaction")
		add(d.SkipLockTables, "--skip-lock-tables")
		add(d.NoColumnStatistics, "--column-statistics=0")
		add(d.Quick, "--quick")
		add(d.IncludeRoutines, "--routines")
		add(d.Socket != "", "--socket="+d.Socket)
		db, selected := d.databaseOption()
		for _, table := range d.ExcludeTables {
			add(true, "--ignore-table="+db+"."+table)
		}
		if d.Database == MariaDB {
			for _, table := range d.ExcludeTablesData {
				add(true, "--ignore-table-data="+db+"."+table)
			}
		}
		add(d.DefaultCharacterSet != "", "--default-character-set="+d.DefaultCharacterSet)
		c.Args = append(c.Args, d.ExtraOptions...)
		add(d.GTIDPurged != "" && d.GTIDPurged != "AUTO", "--set-gtid-purged="+d.GTIDPurged)
		add(!selected, d.DBName)
		if len(d.IncludeTables) > 0 {
			add(true, "--tables")
			c.Args = append(c.Args, d.IncludeTables...)
		}
		c.Args = append(c.Args, d.ExtraOptionsAfterDBName...)
		if d.Database == MySQL && len(d.ExcludeTablesData) > 0 && !d.NoData {
			dataArgs := append([]string{}, c.Args...)
			for _, table := range d.ExcludeTablesData {
				dataArgs = append(dataArgs, "--ignore-table="+db+"."+table)
			}
			if d.NoCreateTables {
				c.Args = dataArgs
			} else {
				triggers := append([]string{}, c.Args...)
				c.Args = append(c.Args, "--no-data", "--skip-triggers")
				dataArgs = append(dataArgs, "--no-create-info", "--skip-triggers", "--skip-routines", "--skip-events", "--set-gtid-purged=OFF")
				triggers = append(triggers, "--no-create-info", "--no-data", "--skip-routines", "--skip-events", "--set-gtid-purged=OFF")
				c.AdditionalArgs = [][]string{dataArgs, triggers}
			}
		}
	case PostgreSQL:
		host := d.Host
		if d.Socket != "" {
			host = d.Socket
		}
		escape := strings.NewReplacer("\\", "\\\\", ":", "\\:")
		entries := []string{host, strconv.Itoa(d.Port), d.DBName, d.UserName, d.Password}
		for i := range entries {
			entries[i] = escape.Replace(entries[i])
		}
		if err = credentialFile(strings.Join(entries, ":") + "\n"); err != nil {
			return nil, err
		}
		for _, item := range os.Environ() {
			key, _, _ := strings.Cut(item, "=")
			if key != "PGPASSWORD" && key != "PGSERVICE" && key != "PGSERVICEFILE" && key != "PGPASSFILE" && key != "PGDATABASE" {
				c.Environment = append(c.Environment, item)
			}
		}
		c.Environment = append(c.Environment, "PGPASSFILE="+c.credentials, "PGDATABASE="+d.DBName)
		c.Args = []string{"-w", "-U", d.UserName, "-h", host, "-p", strconv.Itoa(d.Port)}
		add(d.UseInserts, "--inserts")
		add(d.NoCreateTables, "--data-only")
		add(d.NoData, "--schema-only")
		c.Args = append(c.Args, d.ExtraOptions...)
		for _, table := range d.IncludeTables {
			c.Args = append(c.Args, "-t", table)
		}
		for _, table := range d.ExcludeTables {
			c.Args = append(c.Args, "-T", table)
		}
	case MongoDB:
		c.Args = []string{"--db", d.DBName, "--archive"}
		if d.UserName != "" {
			c.Args = append(c.Args, "--username", d.UserName)
		}
		if d.Password != "" {
			password, _ := json.Marshal(d.Password)
			if err = credentialFile("password: " + string(password) + "\n"); err != nil {
				return nil, err
			}
			c.Args = append(c.Args, "--config", c.credentials)
		}
		if strings.Contains(d.Host, ":") {
			c.Args = append(c.Args, "--host", net.JoinHostPort(d.Host, strconv.Itoa(d.Port)))
		} else {
			c.Args = append(c.Args, "--host", d.Host, "--port", strconv.Itoa(d.Port))
		}
		if d.Collection != "" {
			c.Args = append(c.Args, "--collection", d.Collection)
		}
		if d.AuthenticationDatabase != "" {
			c.Args = append(c.Args, "--authenticationDatabase", d.AuthenticationDatabase)
		}
		c.Args = append(c.Args, d.ExtraOptions...)
	case SQLite:
		path, err := filepath.Abs(d.DBName)
		if err != nil {
			return nil, err
		}
		if _, err = os.Stat(path); err != nil {
			return nil, err
		}
		c.config.DBName = path
		c.Args = []string{"-readonly", "-bail", path}
		tables := d.IncludeTables
		if len(d.ExcludeTables) > 0 {
			all, err := c.config.Tables(ctx)
			if err != nil {
				return nil, err
			}
			tables = nil
			for _, table := range all {
				if !slices.Contains(d.ExcludeTables, table) {
					tables = append(tables, table)
				}
			}
		}
		c.Stdin = "BEGIN;\n"
		if len(d.ExcludeTables) > 0 && len(tables) == 0 {
			c.Stdin += "SELECT 'BEGIN TRANSACTION;';\nSELECT 'COMMIT;';\n"
		} else {
			c.Stdin += ".dump"
			for _, table := range tables {
				if strings.ContainsAny(table, "\r\n\x00") {
					return nil, invalid("SQLite patterns cannot contain line breaks or NUL")
				}
				// SQLite's dot-command parser understands C-style double-quoted tokens.
				c.Stdin += " " + strconv.Quote(table)
			}
			c.Stdin += "\n"
		}
	}
	return c, nil
}

// Tables lists SQLite user tables using its native tool, without a Go SQL driver.
func (d *Dumper) Tables(ctx context.Context) ([]string, error) {
	if d.Database != SQLite {
		return nil, invalid("Tables requires SQLite")
	}
	if d.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d.Timeout)
		defer cancel()
	}
	path, err := filepath.Abs(d.DBName)
	if err != nil {
		return nil, err
	}
	if _, err = os.Stat(path); err != nil {
		return nil, err
	}
	program, err := d.binary("sqlite3")
	if err != nil {
		return nil, err
	}
	var output strings.Builder
	err = d.run(ctx, program, []string{"-readonly", "-bail", "-json", path, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT GLOB 'sqlite_*' ORDER BY name"}, nil, nil, &output)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(output.String()) == "" {
		return nil, nil
	}
	var rows []struct {
		Name string `json:"name"`
	}
	if err = json.Unmarshal([]byte(output.String()), &rows); err != nil {
		return nil, fmt.Errorf("decode SQLite table names: %w", err)
	}
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.Name
	}
	return names, nil
}

func (d *Dumper) binary(name string) (string, error) {
	if d.BinaryPath == "" {
		return name, nil
	}
	return filepath.Abs(filepath.Join(d.BinaryPath, name))
}
