package dbdumper

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var autoIncrement = regexp.MustCompile(` AUTO_INCREMENT=[0-9]+\b`)

// DumpToFile executes a prepared command. A configured Timeout applies to this
// execution too. Direct children are killed and reaped on cancellation. Custom
// Run implementations must honor the command's context themselves.
func (c *Command) DumpToFile(ctx context.Context, path string) error {
	d := &c.config
	if d.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d.Timeout)
		defer cancel()
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return invalid("destination must be a regular file, not a symlink or device")
		}
		if d.Database == SQLite {
			source, err := os.Stat(d.DBName)
			if err != nil {
				return err
			}
			if os.SameFile(source, info) {
				return invalid("SQLite source and destination must differ")
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	var staged []*os.File
	defer func() {
		for _, file := range staged {
			file.Close()
			os.Remove(file.Name())
		}
	}()
	newStage := func() (*os.File, error) {
		file, err := os.CreateTemp(filepath.Dir(path), ".db-dumper-*")
		if err == nil {
			staged = append(staged, file)
		}
		return file, err
	}
	raw, err := newStage()
	if err != nil {
		return err
	}
	if err = d.run(ctx, c.Program, c.Args, c.Environment, strings.NewReader(c.Stdin), raw); err != nil {
		return err
	}
	for _, args := range c.AdditionalArgs {
		if err = d.run(ctx, c.Program, args, c.Environment, nil, raw); err != nil {
			return err
		}
	}
	if err = nonempty(raw); err != nil {
		return err
	}
	if d.SkipAutoIncrement || (d.Database == MariaDB && d.WithoutSandboxMode) {
		if _, err = raw.Seek(0, 0); err != nil {
			return err
		}
		filtered, err := newStage()
		if err != nil {
			return err
		}
		reader := bufio.NewReader(raw)
		first := true
		for {
			if err = ctx.Err(); err != nil {
				return err
			}
			line, readErr := reader.ReadString('\n')
			if !(first && d.Database == MariaDB && d.WithoutSandboxMode && strings.HasPrefix(line, "/*M!") && strings.Contains(line, "sandbox mode")) {
				if d.SkipAutoIncrement && strings.HasPrefix(line, ") ") {
					line = autoIncrement.ReplaceAllString(line, "")
				}
				if _, err = io.WriteString(filtered, line); err != nil {
					return err
				}
			}
			first = false
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				return readErr
			}
		}
		raw = filtered
		if err = nonempty(raw); err != nil {
			return err
		}
	}
	if d.Compressor != nil {
		if _, err = raw.Seek(0, 0); err != nil {
			return err
		}
		compressed, err := newStage()
		if err != nil {
			return err
		}
		program, args := d.Compressor.Command()
		if err = d.run(ctx, program, args, nil, raw, compressed); err != nil {
			return err
		}
		raw = compressed
		if err = nonempty(raw); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if d.Append {
		if _, err = raw.Seek(0, 0); err != nil {
			return err
		}
		output, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(output, raw)
		closeErr := output.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	if err = raw.Close(); err != nil {
		return err
	}
	return os.Rename(raw.Name(), path)
}

func nonempty(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return ErrEmptyDump
	}
	return nil
}
