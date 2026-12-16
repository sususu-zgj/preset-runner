# preset-runner

用预设的 alias 快速启动程序，支持为 alias 指定前置程序（如 Python 解释器）与默认参数，支持提权与非阻塞启动（不阻塞控制台）。仅支持 Windows。

## 构建

```powershell
go build -o prun.exe .
```

## 快速开始

```powershell
# 注册一个 env（如 Python 解释器）
prun env add py C:\Python312\python.exe

# 注册一个 alias，并指定默认 env
prun alias add tool D:\scripts\tool.py --env py --args --verbose

# 运行：实际执行 python.exe D:\scripts\tool.py --verbose
prun tool
```

## 配置

配置为可执行文件同目录下的 `config.json`，不存在时自动创建。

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

- `name` 以字母开头，只能包含字母、数字、下划线。
- `list`、`env`、`alias`、`clear` 为保留名。
- 同名条目、非法名字的条目会被视为无效项，不参与运行，可用 `list --bad` 查看、`clear --bad` 清理。

## 命令

```text
prun <alias> [options] [<alias> [options]]...
prun <command> [subcommand] [options]
```

### 运行 alias

```text
prun <alias> [options] [<alias> [options]]...

  --env <value>        运行环境：优先按 env 名解析，否则当作路径/字面值直接使用
  --raw-env            保留 env 原始值，不做解析
  --reg-env            要求 env 已注册，不能与 --raw-env 同时使用
  --block[=true|false] 阻塞等待程序退出（默认取 alias 的 blocked 设置）
  --args [args...]     该标志之后的所有参数原样传入，并忽略 alias 的默认参数
  --default-args       即使给了 --args 也保留默认参数，默认参数会排在传入参数之前
```

最终执行的命令为：`env 路径 + alias 路径 + 参数`。env 为空时跳过。

`--args` 会吞掉其后的全部参数，其它选项须写在该标志之前。

可以连续给出多个 alias，按给出的顺序依次启动；阻塞模式的 alias 会等待程序退出后再启动下一个。所有 alias 会先全部解析完成，任一解析失败则不会启动任何程序。

### 列表

```text
prun list [--env] [--alias] [--bad] [--detail]

  --env      只列 env
  --alias    只列 alias
  --bad      同时列出无效项
  --detail   输出完整信息，默认只输出名称
```

### 环境

```text
prun env info <name>
prun env add <name> <path>
prun env set <name> <path>
prun env rename <old> <new> [--no-alias]
prun env rm <name> [--no-alias]

  --no-alias  不联动修改引用该 env 的 alias（默认联动）
```

### Alias

```text
prun alias info <name>
prun alias add <name> <path> [options]
prun alias set <name> [options]
prun alias rename <old> <new>
prun alias rm <name>

  --path <path>        程序路径
  --block[=true|false] 是否阻塞等待退出（默认 false）
  --env <value>        默认 env：env 名或字面值
  --args [args...]     默认参数，会吞掉之后的所有参数
```

### 清理

```text
prun clear [options]

  --env      清空所有 env
  --alias    清空所有 alias
  --bad      只清理 --env/--alias 指定类别的无效项，需同时给出 --env 或 --alias
  --config   删除配置文件，优先于其它选项
```

## 路径处理

`env add/set` 与 `alias add/set` 的路径参数会被规范化为绝对路径：

| 输入 | 结果 |
| --- | --- |
| `notepad`、`prog.exe`（无路径分隔符） | 原样保留，运行 alias 时交由系统按 `PATH` 查找 |
| `C:\tools\a.exe`（绝对路径） | 原样保留 |
| `E:foo`（盘符相对路径） | 原样保留，沿用 Windows 语义 |
| `bin\prog.exe`、`.`、`..`（相对路径） | 基于当前工作目录补全为绝对路径 |

## 启动行为

- **阻塞模式**：在当前终端运行，标准输入输出直接连接。
- **非阻塞模式**：启动后立即返回，不等待退出；控制台程序新开一个控制台窗口，GUI 程序直接启动。子进程的标准输入输出不连接到当前终端。
- **提权**：启动时若需要管理员权限，自动通过 UAC（`runas`）重新启动；阻塞模式下会等待提权进程退出。

## 其他

```text
prun --help
prun --version
```
