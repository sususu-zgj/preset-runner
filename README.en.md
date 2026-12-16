# preset-runner

Launch programs quickly through preset aliases. An alias can have a preceding program (e.g. a Python interpreter) and default arguments, and supports elevation and non-blocking startup (without occupying the console). Windows only.

## Build

```powershell
go build -o prun.exe .
```

## Quick start

```powershell
# Register an env (e.g. a Python interpreter)
prun env add py C:\Python312\python.exe

# Register an alias with a default env
prun alias add tool D:\scripts\tool.py --env py --args --verbose

# Run: actually executes python.exe D:\scripts\tool.py --verbose
prun tool
```

## Configuration

The configuration is `config.json` in the same directory as the executable. It is created automatically when missing.

```json
{
  "version": "v0.1.0",
  "envs": [
    { "name": "py", "path": "C:\\Python312\\python.exe" }
  ],
  "aliases": [
    {
      "name": "tool",
      "path": "D:\\scripts\\tool.py",
      "blocked": false,
      "default.args": ["--verbose"],
      "default.env": "py"
    }
  ]
}
```

- `name` must start with a letter and may contain only letters, digits and underscores.
- `list`, `env`, `alias` and `clear` are reserved names.
- Entries with duplicate names or invalid names are treated as invalid: they are not runnable, can be listed with `list --bad` and cleared with `clear --bad`.

## Commands

```text
prun <alias> [options] [<alias> [options]]...
prun <command> [subcommand] [options]
```

### Running an alias

```text
prun <alias> [options] [<alias> [options]]...

  --env <value>        Run env: resolved by env name first, otherwise used as a path/literal
  --raw-env            Keep the raw env value without resolving it
  --reg-env            Require the env to be registered; cannot be used with --raw-env
  --block[=true|false] Wait for the program to exit (default: the alias blocked setting)
  --args [args...]     Pass every following argument verbatim and ignore the alias default args
  --default-args       Keep the default args even when --args is given; defaults come before the given args
```

The final command is `env path + alias path + args`. An empty env is skipped.

`--args` consumes every later argument, so other options must come before it.

Multiple aliases can be given in a row; they are launched in order, and a blocking alias waits for its program to exit before the next one starts. All aliases are parsed before any is launched, so a parse error starts nothing.

### Listing

```text
prun list [--env] [--alias] [--bad] [--detail]

  --env      List envs only
  --alias    List aliases only
  --bad      Also list invalid entries
  --detail   Show full details instead of names only
```

### Envs

```text
prun env info <name>
prun env add <name> <path>
prun env set <name> <path>
prun env rename <old> <new> [--no-alias]
prun env rm <name> [--no-alias]

  --no-alias  Leave aliases referencing the env untouched (default: update them)
```

### Aliases

```text
prun alias info <name>
prun alias add <name> <path> [options]
prun alias set <name> [options]
prun alias rename <old> <new>
prun alias rm <name>

  --path <path>        Program path
  --block[=true|false] Whether to wait for the program to exit (default false)
  --env <value>        Default env: env name or literal value
  --args [args...]     Default args; consumes every later argument
```

### Clearing

```text
prun clear [options]

  --env      Clear all envs
  --alias    Clear all aliases
  --bad      Clear only invalid entries of the categories given by --env/--alias;
             requires --env or --alias
  --config   Delete the config file; takes precedence over other options
```

## Path handling

Path arguments of `env add/set` and `alias add/set` are normalized to absolute paths:

| Input | Result |
| --- | --- |
| `notepad`, `prog.exe` (no path separator) | Kept as-is; resolved through `PATH` by the system when the alias runs |
| `C:\tools\a.exe` (absolute) | Kept as-is |
| `E:foo` (drive-relative) | Kept as-is, following Windows semantics |
| `bin\prog.exe`, `.`, `..` (relative) | Resolved to an absolute path based on the current working directory |

## Launch behavior

- **Blocking mode**: runs in the current terminal, with standard input/output attached directly.
- **Non-blocking mode**: returns immediately without waiting; console programs get a new console window, GUI programs start on their own. The child process standard input/output is not attached to the current terminal.
- **Elevation**: if administrator rights are required, the program is relaunched through UAC (`runas`); in blocking mode it waits for the elevated process to exit.

## Misc

```text
prun --help
prun --version
```
