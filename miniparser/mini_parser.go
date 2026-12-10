package miniparser

import (
	"maps"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// 遵循 GNU 风格的命令行参数解析规则
// 支持短选项、长选项、flag、option、positional args、自定义解析器
// 支持短选项组合（-abc 等价于 -a -b -c），支持短选项带值（-oValue 等价于 -o Value）
// 支持长选项带值（--option=Value 等价于 --option Value）
// 支持选项与位置参数混合（--option Value positional1 positional2 --flag positional3）
// 自定义解析器需使用CustomV获取值
// “--”可以作为选项的值
// 若“--”不作为选项的值，则后续所有参数都作为位置参数
// 必须使用 CustomV 来获取自定义解析器的值，不能使用 BoolV、StringV、IntV、Int64V、FloatV 等方法获取自定义解析器的值
type MiniParser struct {
	requiredOptions map[string]struct{}
	options         map[string]Option
	shortToLong     map[string]string
	customParsers   map[string]CustomParser
	StopAtFirstNonOption bool // 是否在遇到第一个非选项参数（或它的值）时停止解析，后续所有参数都作为位置参数
}

// 返回自定义解析得到的值、消耗了多少个参数
type CustomParser func(args []string, currentIndex int) (value any, consumed int, err error)

// 必须使用完整名字获取值
type ParsedArgs struct {
	positionalArgs []string
	options        map[string]parsedOption
	restArgs       map[string]any // 存储自定义解析器的结果
}

type Option struct {
	Name          string // 选项名称，必须以“--”开头
	ShortName	  string // 可选，选项短名称，必须以“-”开头
	Required      bool   // 此参数是否必须提供
	RequiredValue bool   // 此参数是否必须提供值
	OptionalValue bool   // 此参数是否可以提供值
}

type parsedOption struct {
	Name          string
	Value         string
	HasValue      bool
	OptionalValue bool
	RequiredValue bool
}

func NewMiniParser() *MiniParser {
	return &MiniParser{
		requiredOptions: make(map[string]struct{}),
		options:         make(map[string]Option),
		customParsers:   make(map[string]CustomParser),
		shortToLong:     make(map[string]string),
	}
}

func (mp *MiniParser) Reset() {
	mp.requiredOptions = make(map[string]struct{})
	mp.options = make(map[string]Option)
	mp.customParsers = make(map[string]CustomParser)
	mp.shortToLong = make(map[string]string)
	mp.StopAtFirstNonOption = false
}

func (mp *MiniParser) Clone() *MiniParser {
	clone := &MiniParser{
		requiredOptions: maps.Clone(mp.requiredOptions),
		options:         maps.Clone(mp.options),
		customParsers:   maps.Clone(mp.customParsers),
		shortToLong:     maps.Clone(mp.shortToLong),
		StopAtFirstNonOption: mp.StopAtFirstNonOption,
	}
	return clone
}

// 设置一个选项，覆盖同名的选项和自定义解析器
func (mp *MiniParser) SetOption(opt Option) {
	if opt.Name == "--" {
		panic("option name cannot be '--'")
	}

	_, isLong, _ := optionName(opt.Name)
	if !isLong {
		panic(fmt.Sprintf("option name %q should be a long option name", opt.Name))
	}
	if !ValidOptionName(opt.Name) {
		panic(fmt.Sprintf("invalid option name: %s", opt.Name))
	}

	if opt.RequiredValue && opt.OptionalValue {
        panic(fmt.Sprintf("option %s cannot have both required and optional values", opt.Name))
    }

	if opt.ShortName != "" {
		_, _, isShort := optionName(opt.ShortName)
		if !isShort || !ValidOptionName(opt.ShortName) {
			panic(fmt.Sprintf("invalid short option name: %s", opt.ShortName))
		}
	}

	if existName, exists := mp.shortToLong[opt.ShortName]; exists && existName != opt.Name {
		panic(fmt.Sprintf("short option %s is already used by %s", opt.ShortName, existName))
	}
	mp.DelOption(opt.Name)
    mp.options[opt.Name] = opt
	if opt.ShortName != "" {
		mp.shortToLong[opt.ShortName] = opt.Name
	}
    if opt.Required {
        mp.requiredOptions[opt.Name] = struct{}{}
    }
}

// 设置一个选项的自定义解析器，覆盖同名的选项和自定义解析器
func (mp *MiniParser) SetCustomParser(option Option, parser CustomParser) {
	if parser == nil {
		panic("custom parser cannot be nil")
	}
	mp.SetOption(option)
	mp.customParsers[option.Name] = parser
}

func (mp *MiniParser) DelOption(name string) {
    opt, exists := mp.GetOption(name)
    if !exists {
        return
    }
    delete(mp.options, opt.Name)
    delete(mp.requiredOptions, opt.Name)
    delete(mp.customParsers, opt.Name)
    if opt.ShortName != "" {
        delete(mp.shortToLong, opt.ShortName)
    }
}

func (mp *MiniParser) Parse(args []string) (*ParsedArgs, error) {
	parsed := &ParsedArgs{
		positionalArgs: []string{},
		options:        make(map[string]parsedOption),
		restArgs:       make(map[string]any),
	}
	args = mp.expandShortOptions(args)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			parsed.positionalArgs = append(parsed.positionalArgs, args[i+1:]...)
			break
		}

		name, isLong, isShort := optionName(arg)
		if !isLong && !isShort {
			if mp.StopAtFirstNonOption {
				parsed.positionalArgs = append(parsed.positionalArgs, args[i:]...)
				break
			} else {
				parsed.positionalArgs = append(parsed.positionalArgs, arg)
				continue
			}
		}
		
		opt, exists := mp.GetOption(name)
		if !exists {
			return nil, fmt.Errorf("unknown option: %s", name)
		}
		if parser, exists := mp.customParsers[opt.Name]; exists {
			values, consumed, err := parser(args, i)
			if consumed < 1 {
				panic(fmt.Sprintf("custom parser for %s must consume at least 1 argument", name))
			}
			if err != nil {
				return nil, err
			}
			parsed.restArgs[opt.Name] = values
			i += consumed - 1
			continue
		}

		if isLong {
			if err := mp.parseLong(args, &i, parsed); err != nil {
				return nil, err
			}
		} else if isShort {
			if err := mp.parseShort(args, &i, parsed); err != nil {
				return nil, err
			}
		}
	}

	missingRO := []string{}
	for reqOpt := range mp.requiredOptions {
		_, existInOptions := parsed.options[reqOpt]
		_, existInCustom := parsed.restArgs[reqOpt]
		if !existInOptions && !existInCustom {
			missingRO = append(missingRO, reqOpt)
		}
	}
	if len(missingRO) > 0 {
		return nil, fmt.Errorf("missing required options: %v", missingRO)
	}

	return parsed, nil
}

// 展开 args 中组合的短选项，返回展开后的 args 列表
func (mp *MiniParser) expandShortOptions(args []string) []string {
	expanded := []string{}
	nextIsValue := false
	for i, arg := range args {
		if nextIsValue {
			expanded = append(expanded, arg)
			nextIsValue = false
			continue
		}
		if arg == "--" {
			expanded = append(expanded, args[i:]...)
			break
		}
		
		name, isLong, isShort := optionName(arg)
		if mp.StopAtFirstNonOption && !isLong && !isShort {
			expanded = append(expanded, args[i:]...)
			break
		}

		if !isShort {
			expanded = append(expanded, arg)
			if isLong {
				opt, exists := mp.GetOption(name)
				if exists && opt.RequiredValue && !strings.Contains(arg, "=") {
					nextIsValue = true
				}
			}
			continue
		}

		for j := 1; j < len(arg); j++ {
			shortName := "-" + string(arg[j])
			opt, exists := mp.GetOption(shortName)
			if !exists {
				expanded = append(expanded, "-"+string(arg[j:]))
				break
			}
			if canHaveValue(opt) && j+1 < len(arg) {
				expanded = append(expanded, "-"+string(arg[j:]))
				break
			}
			if opt.RequiredValue {
				nextIsValue = true
			}
			expanded = append(expanded, shortName)
		}
	}
	return expanded
}

func (mp *MiniParser) parseLong(args []string, i *int, parsed *ParsedArgs) error {
	arg := args[*i]
	name, value, hasValue := strings.Cut(arg, "=")
	opt, exists := mp.GetOption(name)

	if !exists {
		return fmt.Errorf("unknown option: %s", name)
	}
	if !canHaveValue(opt) && hasValue {
		return fmt.Errorf("option %s does not accept a value", name)
	}
	if opt.RequiredValue && !hasValue {
		if *i+1 < len(args) {
			value = args[*i+1]
			hasValue = true
			*i += 1
		} else {
			return fmt.Errorf("option %s requires a value", name)
		}
	}

	parsed.options[opt.Name] = parsedOption{
		Name:          opt.Name,
		Value:         value,
		RequiredValue: opt.RequiredValue,
		OptionalValue: opt.OptionalValue,
		HasValue:      hasValue,
	}
	return nil
}

func (mp *MiniParser) parseShort(args []string, i *int, parsed *ParsedArgs) error {
	arg := args[*i]
	
	name := arg[:2]
	value := arg[2:]
	hasValue := len(value) > 0
	opt, exists := mp.GetOption(name)

	if !exists {
		return fmt.Errorf("unknown option: %s", name)
	}
	if !canHaveValue(opt) && hasValue {
		return fmt.Errorf("option %s does not accept a value", name)
	}
	if opt.RequiredValue && !hasValue {
		if *i+1 < len(args) {
			value = args[*i+1]
			hasValue = true
			*i += 1
		} else {
			return fmt.Errorf("option %s requires a value", name)
		}
	}
	parsed.options[opt.Name] = parsedOption{
		Name:          opt.Name,
		Value:         value,
		RequiredValue: opt.RequiredValue,
		OptionalValue: opt.OptionalValue,
		HasValue:      hasValue,
	}
	return nil
}

func (mp *MiniParser) GetOption(name string) (Option, bool) {
	opt, exists := mp.options[name]
	if !exists {
		opt, exists = mp.options[mp.shortToLong[name]]
	}
	return opt, exists
}

func (pa *ParsedArgs) PositionalArgs() []string {
	return slices.Clone(pa.positionalArgs)
}

// 依次返回值，是否有值
func (pa *ParsedArgs) BoolV(name string) (value bool, hasValue bool, err error) {
	opt, exists := pa.options[name]
	if !exists {
		return false, false, nil // 不存在
	}
	if !opt.HasValue { // flag 或 option
		return true, true, nil
	}
	v := strings.ToLower(opt.Value)
	switch v {
	case "true":
		return true, true, nil
	case "false":
		return false, true, nil
	default:
		return false, true, fmt.Errorf("option %s has invalid boolean value: %q", name, opt.Value)
	}
}

// 返回是否存在完整名字为 name 的 flag
// 会将 无值的 option 视为 flag
// 会将 值为 true 的 option 视为 flag
func (pa *ParsedArgs) HasFlag(name string) bool {
	value, hasValue, err := pa.BoolV(name)
	return err == nil && hasValue && value
}

// 依次返回值，是否有值
func (pa *ParsedArgs) StringV(name string) (value string, hasValue bool, err error) {
	opt, exists := pa.options[name]
	if !exists {
		return "", false, nil
	}
	if !opt.HasValue {
		if !opt.RequiredValue && !opt.OptionalValue {
			return "", true, fmt.Errorf("option %s is a flag and has no value", name)
		}
		return "", true, nil
	}
	return opt.Value, true, nil
}

// 依次返回值，是否有值
func (pa *ParsedArgs) IntV(name string) (value int, hasValue bool, err error) {
	opt, exists := pa.options[name]
	if !exists {
		return 0, false, nil
	}
	if !opt.HasValue {
		return 0, true, fmt.Errorf("option %s has no value", name)
	}
	n, err := strconv.Atoi(opt.Value)
	if err != nil {
		return 0, true, fmt.Errorf("option %s: invalid integer %q: %w", name, opt.Value, err)
	}
	return n, true, nil
}

// 依次返回值，是否有值
func (pa *ParsedArgs) Int64V(name string) (value int64, hasValue bool, err error) {
	opt, exists := pa.options[name]
	if !exists {
		return 0, false, nil
	}
	if !opt.HasValue {
		return 0, true, fmt.Errorf("option %s has no value", name)
	}
	n, err := strconv.ParseInt(opt.Value, 10, 64)
	if err != nil {
		return 0, true, fmt.Errorf("option %s: invalid int64 %q: %w", name, opt.Value, err)
	}
	return n, true, nil
}

// 依次返回值，是否有值
func (pa *ParsedArgs) FloatV(name string) (value float64, hasValue bool, err error) {
	opt, exists := pa.options[name]
	if !exists {
		return 0, false, nil
	}
	if !opt.HasValue {
		return 0, true, fmt.Errorf("option %s has no value", name)
	}
	f, err := strconv.ParseFloat(opt.Value, 64)
	if err != nil {
		return 0, true, fmt.Errorf("option %s: invalid float %q: %w", name, opt.Value, err)
	}
	return f, true, nil
}

// hasV 用于判断自定义解析是否得到值
// 返回自定义解析器的值，是否有值；hasV 为 nil 时只要解析器运行过就算有值
func CustomV[T any](pa *ParsedArgs, name string, hasV func(value T) bool) (value T, hasValue bool, err error) {
	v, exists := pa.restArgs[name]
	if !exists {
		return value, false, nil
	}
	value, ok := v.(T)
	if !ok {
		return value, true, fmt.Errorf("custom parser for %s returned value of type %T, expected %T", name, v, value)
	}
	if hasV != nil && !hasV(value) {
		return value, false, nil
	}
	return value, true, nil
}

func canHaveValue(opt Option) bool {
	return opt.RequiredValue || opt.OptionalValue
}

// 返回选项的名称，是否是长选项，是否是短选项
func optionName(arg string) (name string, isLong bool, isShort bool) {
	isLong = strings.HasPrefix(arg, "--") && len(arg) > 2
	isShort = !isLong && strings.HasPrefix(arg, "-") && len(arg) > 1
	name = ""

	if isLong {
		name, _, _ = strings.Cut(arg, "=")
	}
	if isShort {
		name = arg[:2]
	}
	return name, isLong, isShort
}

// ValidOptionName 报告 name 是否是规范的选项名。
// 长选项形如 “--dry-run”：以 “--” 开头，小写字母开头，各单词由单个 “-” 连接，
// 只包含小写字母、数字和 “-”。
// 短选项形如 “-v”：以单个 “-” 开头，后跟一个字母或数字。
func ValidOptionName(name string) bool {
	if rest, ok := strings.CutPrefix(name, "--"); ok {
		prev := byte(0)
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			switch {
			case c >= 'a' && c <= 'z':
			case c >= '0' && c <= '9' && i > 0:
			case c == '-' && i > 0 && i < len(rest)-1 && prev != '-':
			default:
				return false
			}
			prev = c
		}
		return rest != ""
	}

	if len(name) != 2 || name[0] != '-' {
		return false
	}
	c := name[1]
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
