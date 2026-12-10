package rconfig

import "slices"

type Env struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type Alias struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Blocked     bool     `json:"blocked"`
	DefaultArgs []string `json:"default.args"`
	DefaultEnv  string   `json:"default.env"`
}

func (a Alias) Clone() Alias {
	args := slices.Clone(a.DefaultArgs)
	if args == nil {
		args = []string{}
	}
	return Alias{
		Name:        a.Name,
		Path:        a.Path,
		Blocked:     a.Blocked,
		DefaultArgs: args,
		DefaultEnv:  a.DefaultEnv,
	}
}

type runConfigJSON struct {
	Version string  `json:"version"`
	Envs    []Env   `json:"envs"`
	Aliases []Alias `json:"aliases"`
}
