---
title: Processes and output
weight: 5
---

## Inspecting a command

You can prepare a dump command before executing it. In Go, `Prepare` returns a command with a program and argument slice instead of a shell string.

```go
func dumpPrepared(ctx context.Context, dumper *dbdumper.Dumper) error {
	command, err := dumper.Prepare(ctx)
	if err != nil {
		return err
	}
	defer command.Close()

	return command.DumpToFile(ctx, "dump.sql")
}
```

Keep the command open until it has finished. `Close` removes its temporary credential files. Do not log arguments or environment variables that could contain credentials.

## Replacing process execution

Set `Run` to customize native process execution, for example to run the dump tool in a container.

```go
func dumpWithRunner(ctx context.Context, dumper *dbdumper.Dumper) error {
	dumper.Run = func(cmd *exec.Cmd) error {
		return cmd.Run()
	}
	return dumper.DumpToFile(ctx, "dump.sql")
}
```

The command already has its context, input, output and credentials configured. Your runner must wait for completion and return any failure.

## Credentials

The native dump tools receive passwords through private temporary files rather than command-line arguments. Native error output is omitted because it can contain credentials.

Use `errors.Is` with `ErrInvalidConfig`, `ErrInvalidURL` or `ErrEmptyDump` to recognize package errors. `errors.As` can retrieve the underlying process error.

## Output and cancellation

Dumps are written to temporary files beside the destination. A failed dump or compression leaves an existing destination untouched. Make sure there is enough space for both the temporary files and the final dump.

Pass a context to cancel a dump. You can also set `Dumper.Timeout` to limit the complete operation, including compression. A zero timeout adds no package deadline.
