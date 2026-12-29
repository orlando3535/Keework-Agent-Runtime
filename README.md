# Keework Framework

Keework 的任务协调核心和本地任务执行器。此仓库提供独立的源码快照，适合在隔离目录中研究一次任务如何读取输入、申请写入、保存回执和恢复进度。

**源码可见，保留权利。** 按原样进行非商业学习及内部评估的条件见 [许可全文](LICENSE.md)。二次开发、AI 辅助再开发、生产使用、商用、分发和贴牌需要提前取得[书面授权](AUTHORIZATION.md)。独立许可的组件见 [第三方声明](THIRD_PARTY.md)。

## 包含什么

| 目录 | 用途 |
| --- | --- |
| [desktop/core](desktop/core) | Go 单写入协调器、任务分派、预算与审批、协作、调度、记忆索引和恢复 |
| [desktop/runtime](desktop/runtime) | JavaScript 会话、模型函数注入、工具参数校验、工作区边界、读写审批和回执 |
| [examples](examples) 和 [tests](tests) | 本地模拟模型、离线示例和回归用例 |

这两个入口可分别运行。桌面与移动 UI、设计素材、云端账号与计费、模型网关、私有配置、真实会话、发布部署工具和安装包均不随仓库提供。JavaScript 示例不调用外部模型。Go 核心包含可选的终端和本地 CLI 适配器，运行对应功能前须自行配置及授权。请使用专门的临时目录测试，不要把标准输入协议暴露为公共服务。

## 先验真

本版 Ed25519 公钥指纹（SPKI SHA-256）

```text
959c204d372688fbef4a8cd2dcbaf3fa2b8ce358ced70de75872a99b7824ce29
```

建议从独立可信渠道保存指纹与校验器。不要从待核验的陌生副本执行脚本。用可信的 `verify.cjs` 核对另一个已解压目录，校验器只读取文件。

```sh
node verify.cjs /path/to/clean-copy
```

对当前可信检出执行 `node verify.cjs` 可检查原始签名和文件清单。除仓库根目录的 Git 元数据外，增删文件、改动内容或替换公钥均会令原版核验失败。请把编译结果和测试数据放在源码目录之外。清单及来源编号用于离线核对，不报告使用者或设备信息。验证通过仅说明文件与此签名版本相符，无法证明持有商业授权或判断其他作品的来源。

## 运行离线示例

使用 Node.js 22.13 或更新版本，无须安装 npm 依赖。示例在临时目录内运行。更多细节见[运行说明](docs/runtime.md)。

```sh
node examples/offline.js
node --test tests/*.test.js
```

## 运行协调核心

使用 Go 1.25 以上版本和带 SQLite 的 Python 3.12。下列 PowerShell 命令在仓库根目录执行。

```powershell
$env:KEEWORK_MEMORY_PYTHON = (Get-Command python).Source
go -C desktop/core test -count=1 ./...
go -C desktop/core vet ./...
go -C desktop/core build -trimpath -o "$env:TEMP/keework-core.exe" .
& "$env:TEMP/keework-core.exe" --provenance
```

编译结果带有版本和来源编号。标准输入模式也可用 `framework.info` 查询。同一份公开标识可通过 `require('./desktop/runtime').provenance` 读取。
