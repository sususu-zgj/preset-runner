package main

import (
	"fmt"
	"strings"
)

func envInfo(env Env) string {
	name := env.Name
	if name == "" {
		name = "-"
	}
	path := env.Path
	if path == "" {
		path = "-"
	}

	return fmt.Sprintf("name          %s\npath          %s", name, path)
}

func aliasInfo(alias Alias) string {
	path := alias.Path
	if path == "" {
		path = "-"
	}
	args := strings.Join(alias.DefaultArgs, " ")
	if args == "" {
		args = "-"
	}
	env := alias.DefaultEnv
	if env == "" {
		env = "-"
	}

	return fmt.Sprintf("name          %s\npath          %s\nblocked       %t\ndefault.env   %s\ndefault.args  %s",
		alias.Name, path, alias.Blocked, env, args)
}

// 大小写
func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}

	return fmt.Sprintf("%d %s", n, many)
}

// 缩进每行两个空格
func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}

func printSection[T any](first *bool, title string, items []T, render func(T) string) {
	if !*first {
		fmt.Println()
	}
	*first = false

	fmt.Println(title)
	if len(items) == 0 {
		fmt.Println(indent("(none)"))
		return
	}

	for i, item := range items {
		if i > 0 {
			fmt.Println()
		}
		fmt.Println(indent(render(item)))
	}
}
