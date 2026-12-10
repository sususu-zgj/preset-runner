package rconfig

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const CurrentVersion = "v0.1.0"

// alias 和 env 的名字应以大小写字母开头，由大小写字母、数字和下划线组成
var namePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// 为避免与内置命令冲突，以下名称被保留
var reservedNames = []string{
	"list",
	"env",
	"alias",
	"clear",
}

type RunConfig struct {
	Path       string
	version    string
	aliases    map[string]Alias
	envs       map[string]Env
	badAliases []Alias
	badEnvs    []Env
}

func ValidateName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("name cannot be empty")
	}
	if !namePattern.MatchString(name) {
		return errors.New("name must start with a letter and can only contain letters, numbers, and underscores")
	}
	if slices.Contains(reservedNames, name) {
		return errors.New("name is reserved and cannot be used")
	}
	return nil
}

func NewRunConfig(path string) *RunConfig {
	rc := &RunConfig{Path: path}
	rc.reset()
	return rc
}

func (rc *RunConfig) reset() {
	rc.version = CurrentVersion
	rc.envs = make(map[string]Env)
	rc.aliases = make(map[string]Alias)
	rc.badEnvs = []Env{}
	rc.badAliases = []Alias{}
}

func (rc *RunConfig) Version() string {
	return rc.version
}

func (rc *RunConfig) Aliases() []Alias {
	if len(rc.aliases) == 0 {
		return []Alias{}
	}

	aliases := slices.Collect(maps.Values(rc.aliases))
	for i := range aliases {
		aliases[i] = aliases[i].Clone()
	}
	slices.SortFunc(aliases, func(a, b Alias) int { return cmp.Compare(a.Name, b.Name) })

	return aliases
}

func (rc *RunConfig) Envs() []Env {
	if len(rc.envs) == 0 {
		return []Env{}
	}

	envs := slices.Collect(maps.Values(rc.envs))
	slices.SortFunc(envs, func(a, b Env) int { return cmp.Compare(a.Name, b.Name) })

	return envs
}

func (rc *RunConfig) BadAliases() []Alias {
	if len(rc.badAliases) == 0 {
		return []Alias{}
	}

	aliases := slices.Clone(rc.badAliases)
	for i := range aliases {
		aliases[i] = aliases[i].Clone()
	}

	return aliases
}

func (rc *RunConfig) BadEnvs() []Env {
	if len(rc.badEnvs) == 0 {
		return []Env{}
	}

	return slices.Clone(rc.badEnvs)
}

func (rc *RunConfig) AllAliases() []Alias {
	aliases := slices.Concat(rc.Aliases(), rc.BadAliases())
	if len(aliases) == 0 {
		return []Alias{}
	}
	slices.SortStableFunc(aliases, func(a, b Alias) int { return cmp.Compare(a.Name, b.Name) })
	return aliases
}

func (rc *RunConfig) AllEnvs() []Env {
	envs := slices.Concat(rc.Envs(), rc.BadEnvs())
	if len(envs) == 0 {
		return []Env{}
	}
	slices.SortStableFunc(envs, func(a, b Env) int { return cmp.Compare(a.Name, b.Name) })
	return envs
}

func (rc *RunConfig) Alias(name string) (Alias, bool) {
	alias, exists := rc.aliases[name]
	if !exists {
		return Alias{}, false
	}
	return alias.Clone(), true
}

func (rc *RunConfig) Env(name string) (Env, bool) {
	env, exists := rc.envs[name]
	if !exists {
		return Env{}, false
	}
	return env, true
}

func (rc *RunConfig) ExistsAlias(name string) bool {
	_, exists := rc.aliases[name]
	if !exists {
		for _, badAlias := range rc.badAliases {
			if badAlias.Name == name {
				return true
			}
		}
	}
	return exists
}

func (rc *RunConfig) ExistsEnv(name string) bool {
	_, exists := rc.envs[name]
	if !exists {
		for _, badEnv := range rc.badEnvs {
			if badEnv.Name == name {
				return true
			}
		}
	}
	return exists
}

func (rc *RunConfig) AddAlias(alias Alias) error {
	if err := ValidateName(alias.Name); err != nil {
		return err
	}
	if rc.ExistsAlias(alias.Name) {
		return fmt.Errorf("alias '%s' already exists", alias.Name)
	}
	if rc.aliases == nil {
		rc.aliases = make(map[string]Alias)
	}
	rc.aliases[alias.Name] = alias.Clone()
	return nil
}

func (rc *RunConfig) AddEnv(env Env) error {
	if err := ValidateName(env.Name); err != nil {
		return err
	}
	if rc.ExistsEnv(env.Name) {
		return fmt.Errorf("env '%s' already exists", env.Name)
	}
	if rc.envs == nil {
		rc.envs = make(map[string]Env)
	}
	rc.envs[env.Name] = env
	return nil
}

func (rc *RunConfig) RemoveAlias(name string) error {
	if !rc.ExistsAlias(name) {
		return fmt.Errorf("alias '%s' does not exist", name)
	}
	delete(rc.aliases, name)
	rc.badAliases = slices.DeleteFunc(rc.badAliases, func(a Alias) bool { return a.Name == name })
	return nil
}

// 参数 alias 为 true 时，env name 为 name 的 alias env 将会被设为空串，即使 name 未被注册为 env
// 返回被影响的 alias 的数量
func (rc *RunConfig) RemoveEnv(name string, alias bool) (int, error) {
	if !alias && !rc.ExistsEnv(name) {
		return 0, fmt.Errorf("env '%s' does not exist", name)
	}
	aliasCount := 0
	delete(rc.envs, name)
	rc.badEnvs = slices.DeleteFunc(rc.badEnvs, func(e Env) bool { return e.Name == name })
	if alias {
		for _, a := range rc.aliases {
			if a.DefaultEnv == name {
				a.DefaultEnv = ""
				rc.aliases[a.Name] = a
				aliasCount++
			}
		}
		for i := range rc.badAliases {
			if rc.badAliases[i].DefaultEnv == name {
				rc.badAliases[i].DefaultEnv = ""
				aliasCount++
			}
		}
	}
	return aliasCount, nil
}

func (rc *RunConfig) ClearBadAliases() int {
	count := len(rc.badAliases)
	rc.badAliases = []Alias{}
	return count
}

func (rc *RunConfig) ClearBadEnvs() int {
	count := len(rc.badEnvs)
	rc.badEnvs = []Env{}
	return count
}

// 只更新正常的 alias，bad alias 需修改文件
func (rc *RunConfig) UpdateAlias(alias Alias) error {
	if err := ValidateName(alias.Name); err != nil {
		return err
	}
	if _, exists := rc.aliases[alias.Name]; !exists {
		return fmt.Errorf("alias '%s' does not exist", alias.Name)
	}
	rc.aliases[alias.Name] = alias.Clone()
	return nil
}

// 只更新正常的 env，bad env 需修改文件
func (rc *RunConfig) UpdateEnv(env Env) error {
	if err := ValidateName(env.Name); err != nil {
		return err
	}
	if _, exists := rc.envs[env.Name]; !exists {
		return fmt.Errorf("env '%s' does not exist", env.Name)
	}
	rc.envs[env.Name] = env
	return nil
}

func (rc *RunConfig) RenameAlias(oldName, newName string) error {
	if oldName == newName {
		return fmt.Errorf("old name and new name are the same: '%s'", oldName)
	}
	if !rc.ExistsAlias(oldName) {
		return fmt.Errorf("alias '%s' does not exist", oldName)
	}
	if rc.ExistsAlias(newName) {
		return fmt.Errorf("alias '%s' already exists", newName)
	}
	if err := ValidateName(newName); err != nil {
		return err
	}

	if alias, exists := rc.aliases[oldName]; exists {
		delete(rc.aliases, oldName)
		alias.Name = newName
		rc.aliases[newName] = alias
	}
	for i := range rc.badAliases {
		if rc.badAliases[i].Name == oldName {
			rc.badAliases[i].Name = newName
		}
	}

	return nil
}

func (rc *RunConfig) RenameEnv(oldName, newName string, alias bool) error {
	if oldName == newName {
		return fmt.Errorf("old name and new name are the same: '%s'", oldName)
	}
	if !rc.ExistsEnv(oldName) {
		return fmt.Errorf("env '%s' does not exist", oldName)
	}
	if rc.ExistsEnv(newName) {
		return fmt.Errorf("env '%s' already exists", newName)
	}
	if err := ValidateName(newName); err != nil {
		return err
	}

	if env, exists := rc.envs[oldName]; exists {
		delete(rc.envs, oldName)
		env.Name = newName
		rc.envs[newName] = env
	}
	for i := range rc.badEnvs {
		if rc.badEnvs[i].Name == oldName {
			rc.badEnvs[i].Name = newName
		}
	}

	if alias {
		for aliasName, alias := range rc.aliases {
			if alias.DefaultEnv == oldName {
				alias.DefaultEnv = newName
				rc.aliases[aliasName] = alias
			}
		}
		for i, alias := range rc.badAliases {
			if alias.DefaultEnv == oldName {
				alias.DefaultEnv = newName
				rc.badAliases[i] = alias
			}
		}
	}
	return nil
}

func (rc *RunConfig) Load() error {
	if strings.TrimSpace(rc.Path) == "" {
		return errors.New("path cannot be empty")
	}

	data, err := os.ReadFile(rc.Path)
	if errors.Is(err, os.ErrNotExist) {
		rc.reset()
		return nil
	} else if err != nil {
		return fmt.Errorf("failed to read config file: %w", err)
	}

	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(data)) == 0 {
		rc.reset()
		return nil
	}
	if err := json.Unmarshal(data, rc); err != nil {
		return fmt.Errorf("failed to parse config file: %w", err)
	}

	return nil
}

func (rc *RunConfig) Save() error {
	if strings.TrimSpace(rc.Path) == "" {
		return errors.New("path cannot be empty")
	}
	if err := os.MkdirAll(filepath.Dir(rc.Path), 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	var buf bytes.Buffer
	if err := rc.encode(&buf); err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}
	tmp := rc.Path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0644); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}
	if err := os.Rename(tmp, rc.Path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("failed to rename config file: %w", err)
	}
	return nil
}

// 防止HTML转义
func (rc *RunConfig) encode(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")

	return enc.Encode(toRunConfigJson(rc))
}

func (rc *RunConfig) Delete() error {
	if strings.TrimSpace(rc.Path) == "" {
		return errors.New("path cannot be empty")
	}
	if info, err := os.Stat(rc.Path); err == nil && info.IsDir() {
		return errors.New("path must be a file, not a directory")
	}
	if err := os.Remove(rc.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to delete config file: %w", err)
	}

	rc.reset()
	return nil
}

func (rc RunConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(toRunConfigJson(&rc))
}

func (rc *RunConfig) UnmarshalJSON(data []byte) error {
	var head struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return fmt.Errorf("failed to parse config version: %w", err)
	}
	fromV := head.Version
	Migrate(data, fromV, CurrentVersion)

	dec := json.NewDecoder(bytes.NewReader(data))
	var rcjson *runConfigJSON
	if err := dec.Decode(&rcjson); err != nil {
		return err
	}
	if rcjson == nil {
		return errors.New("config cannot be null")
	}
	next := toRunConfig(rcjson, rc.Path)
	*rc = next
	return nil
}

func toRunConfigJson(rc *RunConfig) runConfigJSON {
	return runConfigJSON{
		Version: rc.version,
		Envs:    rc.AllEnvs(),
		Aliases: rc.AllAliases(),
	}
}

// 重名的 alias/env 会被放入 badAliases/badEnvs 中
func toRunConfig(rcjson *runConfigJSON, path string) RunConfig {
	envs := slices.Clone(rcjson.Envs)
	aliases := slices.Clone(rcjson.Aliases)
	for i := range aliases {
		aliases[i] = aliases[i].Clone()
	}
	slices.SortStableFunc(envs, func(a, b Env) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortStableFunc(aliases, func(a, b Alias) int { return cmp.Compare(a.Name, b.Name) })
	rc := RunConfig{
		Path:       path,
		version:    rcjson.Version,
		envs:       make(map[string]Env, len(envs)),
		aliases:    make(map[string]Alias, len(aliases)),
		badEnvs:    []Env{},
		badAliases: []Alias{},
	}

	aliasCount := make(map[string]int)
	envCount := make(map[string]int)

	for _, alias := range aliases {
		aliasCount[alias.Name]++
	}
	for _, env := range envs {
		envCount[env.Name]++
	}

	for _, alias := range aliases {
		if count := aliasCount[alias.Name]; count > 1 {
			rc.badAliases = append(rc.badAliases, alias)
		} else if err := ValidateName(alias.Name); err != nil {
			rc.badAliases = append(rc.badAliases, alias)
		} else {
			rc.aliases[alias.Name] = alias
		}
	}

	for _, env := range envs {
		if count := envCount[env.Name]; count > 1 {
			rc.badEnvs = append(rc.badEnvs, env)
		} else if err := ValidateName(env.Name); err != nil {
			rc.badEnvs = append(rc.badEnvs, env)
		} else {
			rc.envs[env.Name] = env
		}
	}

	return rc
}

// DO NOTING
func Migrate(data []byte, fromV string, toV string) error {
	return nil
}
