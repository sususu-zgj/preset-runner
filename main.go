package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sususu-zgj/preset-runner/internal/config"
	"github.com/sususu-zgj/preset-runner/miniparser"
)

const defaultConfigFile = "config.json"

type Option = miniparser.Option
type Env = rconfig.Env
type Alias = rconfig.Alias
type RunConfig = rconfig.RunConfig

func main() {
	if len(os.Args) < 2 {
		help()
		return
	}

	parser := miniparser.NewMiniParser()
	parser.StopAtFirstNonOption = true
	parser.SetOption(Option{Name: "--help", ShortName: "-h"})
	parser.SetOption(Option{Name: "--version", ShortName: "-v"})

	parsed, err := parser.Parse(os.Args[1:])
	if err != nil {
		fail(err)
	}
	if parsed.HasFlag("--help") {
		help()
		return
	}
	if parsed.HasFlag("--version") {
		version()
		return
	}

	positionalArgs := parsed.PositionalArgs()
	if len(positionalArgs) == 0 {
		help()
		return
	}

	switch positionalArgs[0] {
	case "list":
		if err := list(positionalArgs[1:]); err != nil {
			fail(err)
		}
	case "env":
		if err := env(positionalArgs[1:]); err != nil {
			fail(err)
		}
	case "alias":
		if err := alias(positionalArgs[1:]); err != nil {
			fail(err)
		}
	case "clear":
		if err := clear(positionalArgs[1:]); err != nil {
			fail(err)
		}
	default:
		if err := runCommand(positionalArgs); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "prun:", err)
	os.Exit(1)
}

// 返回可执行文件所在目录
var executableDir = func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

// 解析配置路径。
func resolvePath(customPath string) (string, error) {
	dir, err := executableDir()
	if err != nil {
		return "", fmt.Errorf("failed to locate executable: %w", err)
	}

	if customPath == "" {
		customPath = defaultConfigFile
	}

	return filepath.Join(dir, customPath), nil
}

// 将用户输入的路径转为绝对路径。
// 裸命令名、盘符相对路径（如 E:foo）与已是绝对路径时原样返回，其余基于当前工作目录补全。
func resolveCommandPath(name string) (string, error) {
	if name == "" || filepath.IsAbs(name) {
		return name, nil
	}
	if filepath.Base(name) == name && name != "." && name != ".." {
		return name, nil
	}
	if filepath.VolumeName(name) != "" {
		return name, nil
	}

	abs, err := filepath.Abs(name)
	if err != nil {
		return "", fmt.Errorf("failed to resolve %q: %w", name, err)
	}

	return abs, nil
}

func help() {
	fmt.Printf(`prun - launch programs through preset aliases

Usage:
  prun <alias> [options] [<alias> [options]]...
  prun <command> [subcommand] [options]

Commands:
  -h, --help                Show this help
  -v, --version             Show version
  list                      List envs and aliases
  env                       Manage run environments
  alias                     Manage program aliases
  clear                     Clear the config file or invalid entries

Running an alias:
  prun <alias> [options] [<alias> [options]]...

  Multiple aliases are launched in the given order; a blocked alias waits for its program to exit before the next alias starts.
  --env <value>             Run env: resolved through envs, otherwise used as-is
  --raw-env                 Keep the raw env value instead of resolving it
  --reg-env                 Require the env to be registered; cannot be used with --raw-env
  --block[=true|false]      Wait for the program to exit (default: the alias setting)
  --args [args...]          Every argument after this flag is passed verbatim, and the alias default args are ignored
  --default-args            Keep the alias default args even when --args is given, the alias default args are prepended to the given args

Listing:
  prun list [--env] [--alias] [--bad] [--detail]
    --env                   Only envs
    --alias                 Only aliases
    --bad                   Also list invalid entries
    --detail                Show full details instead of names only

Environments:
  prun env info <name>
  prun env add <name> <path>
  prun env set <name> <path>
  prun env rename <old> <new> [--no-alias]
  prun env rm <name> [--no-alias]
    --no-alias              Leave aliases untouched (default: update them)

Aliases:
  prun alias info <name>
  prun alias add <name> <path> [options]
  prun alias set <name> [options]
  prun alias rename <old> <new>
  prun alias rm <name>
    --path <path>           Program path
    --block[=true|false]    Wait for the program to exit (default false)
    --env <value>           Default env: env name or literal value
    --args [args...]        Default arguments; consumes every later argument

Clear:
  prun clear [options]
    --env                   Clear all envs
    --alias                 Clear all aliases
    --bad                   Clear only invalid entries; requires --env or --alias
    --config                Delete the config file entirely

Names:
  Start with a letter; letters, digits and underscores only.
  list, alias, env and clear are reserved.

`)
}

func version() {
	fmt.Println("prun version 0.1.0")
}

func list(args []string) error {
	parser := miniparser.NewMiniParser()
	parser.SetOption(Option{Name: "--env"})
	parser.SetOption(Option{Name: "--alias"})
	parser.SetOption(Option{Name: "--bad"})
	parser.SetOption(Option{Name: "--detail"})

	parsed, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if extra := parsed.PositionalArgs(); len(extra) > 0 {
		return fmt.Errorf("unexpected argument %q", extra[0])
	}

	lsEnv, lsAlias, withBad := parsed.HasFlag("--env"), parsed.HasFlag("--alias"), parsed.HasFlag("--bad")
	withDetail := parsed.HasFlag("--detail")

	configPath, err := resolvePath("")
	if err != nil {
		return err
	}
	rc := rconfig.NewRunConfig(configPath)
	if err := rc.Load(); err != nil {
		return err
	}

	showEnv := !lsAlias || lsEnv
	showAlias := !lsEnv || lsAlias

	envRender, aliasRender := envName, aliasName
	if withDetail {
		envRender, aliasRender = envInfo, aliasInfo
	}

	lsCmd := "prun list"
	if lsEnv && !lsAlias {
		lsCmd = "prun list --env"
	} else if lsAlias && !lsEnv {
		lsCmd = "prun list --alias"
	}

	firstSection := true
	envCount, aliasCount := 0, 0

	if showEnv {
		envs, badEnvs := rc.Envs(), rc.BadEnvs()
		envCount = len(envs)

		printSection(&firstSection, "env:", envs, envRender, withDetail)

		if withBad {
			envCount += len(badEnvs)
			printSection(&firstSection, "bad env:", badEnvs, envRender, withDetail)
		} else if len(badEnvs) > 0 {
			hint := fmt.Sprintf("has %s, use %s --bad to see", plural(len(badEnvs), "bad env", "bad envs"), lsCmd)
			fmt.Println(indent(hint))
		}
	}

	if showAlias {
		aliases, badAliases := rc.Aliases(), rc.BadAliases()
		aliasCount = len(aliases)

		printSection(&firstSection, "alias:", aliases, aliasRender, withDetail)

		if withBad {
			aliasCount += len(badAliases)
			printSection(&firstSection, "bad alias:", badAliases, aliasRender, withDetail)
		} else if len(badAliases) > 0 {
			hint := fmt.Sprintf("has %s, use %s --bad to see", plural(len(badAliases), "bad alias", "bad aliases"), lsCmd)
			fmt.Println(indent(hint))
		}
	}

	switch {
	case showEnv && showAlias:
		fmt.Printf("%s, %s in total\n", plural(envCount, "env", "envs"), plural(aliasCount, "alias", "aliases"))
	case showEnv:
		fmt.Printf("%s in total\n", plural(envCount, "env", "envs"))
	default:
		fmt.Printf("%s in total\n", plural(aliasCount, "alias", "aliases"))
	}

	return nil
}

func alias(args []string) error {
	parser := miniparser.NewMiniParser()
	parser.SetOption(Option{Name: "--path", RequiredValue: true})
	parser.SetOption(Option{Name: "--block", OptionalValue: true})
	parser.SetOption(Option{Name: "--env", RequiredValue: true})
	parser.SetCustomParser(Option{Name: "--args", RequiredValue: true}, argsParser)

	parsed, err := parser.Parse(args)
	if err != nil {
		return err
	}
	positionalArgs := parsed.PositionalArgs()
	if len(positionalArgs) == 0 {
		help()
		return nil
	}

	pLen := len(positionalArgs)
	want := 2
	switch positionalArgs[0] {
	case "info", "set", "rm":
	case "add", "rename":
		want = 3
	default:
		return fmt.Errorf("unknown subcommand %q for alias", positionalArgs[0])
	}
	if pLen < want {
		return fmt.Errorf("missing argument for subcommand %q", positionalArgs[0])
	}
	if pLen > want {
		return fmt.Errorf("too many arguments %v for subcommand %q", positionalArgs[want:], positionalArgs[0])
	}

	isBlock, hasBlock, err := parsed.BoolV("--block")
	if err != nil {
		return err
	}
	path, hasPath, err := parsed.StringV("--path")
	if err != nil {
		return err
	}
	env, hasEnv, err := parsed.StringV("--env")
	if err != nil {
		return err
	}
	argsValue, hasArgs, err := miniparser.CustomV[[]string](parsed, "--args", nil)
	if err != nil {
		return err
	}
	if !hasArgs {
		argsValue = []string{}
	}

	switch positionalArgs[0] {
	case "info", "rename", "rm":
		if hasPath || hasBlock || hasEnv || hasArgs {
			return fmt.Errorf("subcommand %q does not accept any options", positionalArgs[0])
		}
	case "add":
		if hasPath {
			return fmt.Errorf("subcommand %q does not accept --path option", positionalArgs[0])
		}
	}

	configPath, err := resolvePath("")
	if err != nil {
		return err
	}
	rc := rconfig.NewRunConfig(configPath)
	if err := rc.Load(); err != nil {
		return err
	}

	switch positionalArgs[0] {
	case "info":
		name := positionalArgs[1]
		alias, exists := rc.Alias(name)
		if !exists {
			return fmt.Errorf("alias %q not found", name)
		}
		fmt.Println(aliasInfo(alias))
	case "add":
		name := positionalArgs[1]
		aliasPath, err := resolveCommandPath(positionalArgs[2])
		if err != nil {
			return err
		}
		if hasEnv {
			env, err = resolveCommandPath(env)
			if err != nil {
				return err
			}
		}
		if err := rc.AddAlias(Alias{Name: name, Path: aliasPath, Blocked: isBlock, DefaultEnv: env, DefaultArgs: argsValue}); err != nil {
			return err
		}
		if err := rc.Save(); err != nil {
			return err
		}
		fmt.Printf("added alias %q\n", name)
	case "set":
		name := positionalArgs[1]
		alias, exists := rc.Alias(name)
		if !exists {
			return fmt.Errorf("alias %q not found", name)
		}
		if hasPath {
			aliasPath, err := resolveCommandPath(path)
			if err != nil {
				return err
			}
			alias.Path = aliasPath
		}
		if hasBlock {
			alias.Blocked = isBlock
		}
		if hasEnv {
			defaultEnv, err := resolveCommandPath(env)
			if err != nil {
				return err
			}
			alias.DefaultEnv = defaultEnv
		}
		if hasArgs {
			alias.DefaultArgs = argsValue
		}
		if err := rc.UpdateAlias(alias); err != nil {
			return err
		}
		if err := rc.Save(); err != nil {
			return err
		}
		fmt.Printf("updated alias %q\n", name)
	case "rename":
		oldName, newName := positionalArgs[1], positionalArgs[2]
		if err := rc.RenameAlias(oldName, newName); err != nil {
			return err
		}
		if err := rc.Save(); err != nil {
			return err
		}
		fmt.Printf("renamed alias %q to %q\n", oldName, newName)
	case "rm":
		name := positionalArgs[1]
		if err := rc.RemoveAlias(name); err != nil {
			return err
		}
		if err := rc.Save(); err != nil {
			return err
		}
		fmt.Printf("removed alias %q\n", name)
	}

	return nil
}

func env(args []string) error {
	parser := miniparser.NewMiniParser()
	parser.SetOption(Option{Name: "--no-alias"})

	parsed, err := parser.Parse(args)
	if err != nil {
		return err
	}
	positionalArgs := parsed.PositionalArgs()
	if len(positionalArgs) == 0 {
		help()
		return nil
	}

	noAlias := parsed.HasFlag("--no-alias")
	switch positionalArgs[0] {
	case "info", "add", "set":
		if noAlias {
			return fmt.Errorf("--no-alias is not applicable to this command")
		}
	}

	pLen := len(positionalArgs)
	want := 2
	switch positionalArgs[0] {
	case "info", "rm":
	case "add", "set", "rename":
		want = 3
	default:
		return fmt.Errorf("unknown subcommand %q for env", positionalArgs[0])
	}
	if pLen < want {
		return fmt.Errorf("missing argument for subcommand %q", positionalArgs[0])
	}
	if pLen > want {
		return fmt.Errorf("too many arguments %v for subcommand %q", positionalArgs[want:], positionalArgs[0])
	}

	configPath, err := resolvePath("")
	if err != nil {
		return err
	}
	rc := rconfig.NewRunConfig(configPath)
	if err := rc.Load(); err != nil {
		return err
	}

	switch positionalArgs[0] {
	case "info":
		name := positionalArgs[1]
		env, exists := rc.Env(name)
		if !exists {
			return fmt.Errorf("env %q not found", name)
		}
		fmt.Println(envInfo(env))
	case "add":
		name, path := positionalArgs[1], positionalArgs[2]
		envPath, err := resolveCommandPath(path)
		if err != nil {
			return err
		}
		if err := rc.AddEnv(Env{Name: name, Path: envPath}); err != nil {
			return err
		}
		if err := rc.Save(); err != nil {
			return err
		}
		fmt.Printf("added env %q\n", name)
	case "set":
		name, path := positionalArgs[1], positionalArgs[2]
		envPath, err := resolveCommandPath(path)
		if err != nil {
			return err
		}
		if err := rc.UpdateEnv(Env{Name: name, Path: envPath}); err != nil {
			return err
		}
		if err := rc.Save(); err != nil {
			return err
		}
		fmt.Printf("updated env %q\n", name)
	case "rename":
		oldName, newName := positionalArgs[1], positionalArgs[2]
		noAlias := parsed.HasFlag("--no-alias")
		if err := rc.RenameEnv(oldName, newName, !noAlias); err != nil {
			return err
		}
		if err := rc.Save(); err != nil {
			return err
		}
		fmt.Printf("renamed env %q to %q\n", oldName, newName)
	case "rm":
		name := positionalArgs[1]
		noAlias := parsed.HasFlag("--no-alias")
		if _, err := rc.RemoveEnv(name, !noAlias); err != nil {
			return err
		}
		if err := rc.Save(); err != nil {
			return err
		}
		fmt.Printf("removed env %q\n", name)
	}
	return nil
}

func clear(args []string) error {
	parser := miniparser.NewMiniParser()
	parser.SetOption(Option{Name: "--env"})
	parser.SetOption(Option{Name: "--alias"})
	parser.SetOption(Option{Name: "--bad"})
	parser.SetOption(Option{Name: "--config"})

	parsed, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if extra := parsed.PositionalArgs(); len(extra) > 0 {
		return fmt.Errorf("unexpected argument %q", extra[0])
	}

	clearEnv, clearAlias := parsed.HasFlag("--env"), parsed.HasFlag("--alias")
	clearBad, clearConfig := parsed.HasFlag("--bad"), parsed.HasFlag("--config")

	if !clearEnv && !clearAlias && !clearBad && !clearConfig {
		help()
		return nil
	}

	configPath, err := resolvePath("")
	if err != nil {
		return err
	}
	rc := rconfig.NewRunConfig(configPath)
	if err := rc.Load(); err != nil {
		return err
	}

	// --config 优先级最高，忽略其它选项
	if clearConfig {
		if !confirm(fmt.Sprintf("Delete the config file \"%s\"?", configPath)) {
			fmt.Println("cancelled")
			return nil
		}
		if err := rc.Delete(); err != nil {
			return err
		}
		fmt.Println("deleted config file")
		return nil
	}

	// 存在 --bad 时只清理指定类别的无效项，未指定类别则不清理任何内容。
	var clearEnvs, clearAliases, clearBadEnvs, clearBadAliases bool
	if clearBad {
		clearBadEnvs = clearEnv
		clearBadAliases = clearAlias
	} else {
		clearEnvs = clearEnv
		clearAliases = clearAlias
	}

	pending := 0
	if clearEnvs {
		pending += len(rc.Envs())
	}
	if clearAliases {
		pending += len(rc.Aliases())
	}
	if clearBadEnvs {
		pending += len(rc.BadEnvs())
	}
	if clearBadAliases {
		pending += len(rc.BadAliases())
	}
	if pending == 0 {
		fmt.Println("nothing to clear")
		return nil
	}

	targets := []string{}
	if clearEnvs {
		targets = append(targets, "all envs")
	}
	if clearAliases {
		targets = append(targets, "all aliases")
	}
	if clearBadEnvs {
		targets = append(targets, "invalid envs")
	}
	if clearBadAliases {
		targets = append(targets, "invalid aliases")
	}
	if !confirm(fmt.Sprintf("Clear %s?", strings.Join(targets, ", "))) {
		fmt.Println("cancelled")
		return nil
	}

	cleared := []string{}
	if clearBadEnvs {
		if n := rc.ClearBadEnvs(); n > 0 {
			cleared = append(cleared, plural(n, "invalid env", "invalid envs"))
		}
	}
	if clearBadAliases {
		if n := rc.ClearBadAliases(); n > 0 {
			cleared = append(cleared, plural(n, "invalid alias", "invalid aliases"))
		}
	}
	if clearEnvs {
		n := 0
		for _, e := range rc.Envs() {
			if _, err := rc.RemoveEnv(e.Name, true); err != nil {
				return err
			}
			n++
		}
		if n > 0 {
			cleared = append(cleared, plural(n, "env", "envs"))
		}
	}
	if clearAliases {
		n := 0
		for _, a := range rc.Aliases() {
			if err := rc.RemoveAlias(a.Name); err != nil {
				return err
			}
			n++
		}
		if n > 0 {
			cleared = append(cleared, plural(n, "alias", "aliases"))
		}
	}

	if err := rc.Save(); err != nil {
		return err
	}
	fmt.Printf("cleared %s\n", strings.Join(cleared, ", "))
	return nil
}

// 打印提示并从标准输入读取一行，仅当输入为 "yes"（忽略大小写）时返回 true。
func confirm(prompt string) bool {
	fmt.Printf("%s [yes/no]: ", prompt)
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(scanner.Text()), "yes")
}

// --args 解析器，将 --args 后的所有参数作为 --args 的值
func argsParser(args []string, currentIndex int) (value any, consumed int, err error) {
	values := []string{}
	for i := currentIndex + 1; i < len(args); i++ {
		values = append(values, args[i])
	}
	return values, len(values) + 1, nil
}

func runCommand(args []string) error {
	aliases := []Alias{}
	for rest := args; len(rest) > 0; {
		alias, remaining, err := makeAlias(rest[0], rest[1:])
		if err != nil {
			return err
		}
		aliases = append(aliases, alias)
		rest = remaining
	}
	for _, alias := range aliases {
		if err := launch(alias); err != nil {
			return err
		}
	}
	return nil
}

// makeAlias 解析 aliasName 及其选项，返回拼装好的 alias 与剩余的位置参数。
// 剩余的位置参数供调用方交给下一个 alias 继续解析。
func makeAlias(aliasName string, args []string) (alias Alias, remaining []string, err error) {
	parser := miniparser.NewMiniParser()
	parser.StopAtFirstNonOption = true
	parser.SetOption(Option{Name: "--env", RequiredValue: true})
	parser.SetOption(Option{Name: "--raw-env"})
	parser.SetOption(Option{Name: "--reg-env"})
	parser.SetOption(Option{Name: "--block", OptionalValue: true})
	parser.SetCustomParser(Option{Name: "--args", RequiredValue: true}, argsParser)
	parser.SetOption(Option{Name: "--default-args"})

	parsed, err := parser.Parse(args)
	if err != nil {
		return alias, nil, err
	}
	remaining = parsed.PositionalArgs()

	env, hasEnv, err := parsed.StringV("--env")
	if err != nil {
		return alias, nil, err
	}
	regEnv := parsed.HasFlag("--reg-env")
	rawEnv := parsed.HasFlag("--raw-env")
	if regEnv && rawEnv {
		return alias, nil, fmt.Errorf("--reg-env cannot be used with --raw-env")
	}
	isBlock, hasBlock, err := parsed.BoolV("--block")
	if err != nil {
		return alias, nil, err
	}

	configPath, err := resolvePath("")
	if err != nil {
		return alias, nil, err
	}
	rc := rconfig.NewRunConfig(configPath)
	if err := rc.Load(); err != nil {
		return alias, nil, err
	}

	a, exists := rc.Alias(aliasName)
	if !exists {
		return alias, nil, fmt.Errorf("alias %q not found", aliasName)
	}

	if hasBlock {
		a.Blocked = isBlock
	}

	if hasEnv {
		a.DefaultEnv = env
	}
	if regEnv {
		if _, exists := rc.Env(a.DefaultEnv); !exists {
			return alias, nil, fmt.Errorf("env %q not found", a.DefaultEnv)
		}
	}
	if !rawEnv {
		if e, exists := rc.Env(a.DefaultEnv); exists {
			a.DefaultEnv = e.Path
		}
	}

	argsValue, hasArgs, err := miniparser.CustomV[[]string](parsed, "--args", nil)
	if err != nil {
		return alias, nil, err
	}
	if hasArgs {
		if parsed.HasFlag("--default-args") {
			a.DefaultArgs = append(a.DefaultArgs, argsValue...)
		} else {
			a.DefaultArgs = argsValue
		}
	}
	return a, remaining, nil
}
