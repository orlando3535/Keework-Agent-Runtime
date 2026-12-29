<div align="center">

# Keework Agent Runtime

> **状态：已淘汰**　这版目前是被淘汰的旧版核心，不再作为主线维护；如有需要，可自取。

**让 AI Agent 真正能干活，又不会把项目搞乱。**

Keework Framework 的开源本地任务协调核心与执行器：任务分派、写入审批、幂等回执、工作区边界与中断恢复。

**最快验证**　`node examples/offline.js`　无需账号、模型密钥或 `npm install`

[![License](./docs/images/badges/license.svg)](./LICENSE.md)
![Node.js](./docs/images/badges/node.svg)
![Go](./docs/images/badges/go.svg)

**目录** · [它解决什么问题](#它解决什么问题) · [当前阶段](#当前阶段) · [包含什么，不包含什么](#包含什么不包含什么) · [核心能力](#核心能力) · [一分钟理解](#一分钟理解) · [先验真](#先验真) · [快速开始](#快速开始) · [最小接入](#最小接入) · [仓库地图](#仓库地图) · [相关文档](#相关文档) · [参与开发](#参与开发) · [许可证](#许可证)

</div>

---

## 它解决什么问题

让模型真的操作本地项目，难点不只在调用模型。一次工具调用要经过参数校验、路径边界判断、写前审批、失败恢复和结果确认。进程退出、重试、并发提交或用户中途补充要求时，这些环节都必须保持一致。

Keework Framework 把这些容易做错的部分，从桌面产品中抽出来，做成两个可以独立运行、独立测试的入口：

- **Go 单写入协调核心**：管理项目、任务、分工、预算、审批、调度、记忆与恢复；
- **JavaScript 本地执行器**：接收宿主注入的模型函数，校验工具调用，限制工作区边界，逐次审批写入，并把结果保存为可重放的回执。

本仓库交付的是可审阅、可编译、可离线验证的 Keework 核心源码。完整 Keework 产品的界面、账号、云服务与安装包不在本仓库。

## 当前阶段

- 本仓库是 **Keework Agent Runtime 1.1.0**，属于 Keework Framework 的旧版核心；目前已被淘汰，不再作为主线维护，保留供参考与自取。包含任务协调核心与本地执行器两个入口。
- 两个入口可分别运行。JavaScript 示例不调用外部模型；Go 核心的可选终端与本地 CLI 适配器在运行对应功能前须自行配置并遵守相关组件的许可。
- 桌面与移动 UI、设计素材、云端账号与计费、模型网关、私有配置、真实会话、发布部署工具和安装包均不随仓库提供。
- **本仓库不适合直接作为公开服务部署。** 标准输入协议面向本机父进程通信；请使用专门的临时目录测试，避免把协议暴露到网络。

> **许可说明**　本仓库依据 [Keework Open Source License](./LICENSE.md) 授权：以 Apache License 2.0 为基础，附加多租户 SaaS 与标识保留条件。完整条款见[许可证](#许可证)。

## 包含什么，不包含什么

| 包含 | 说明 |
| --- | --- |
| [desktop/core](desktop/core) | Go 单写入协调核心：项目状态、任务协作、预算与审批、调度与恢复、记忆索引、会话宿主 |
| [desktop/runtime](desktop/runtime) | JavaScript 本地执行器：模型函数注入、工具参数校验、工作区边界、写入审批、幂等回执和子任务 |
| [examples](examples) 与 [tests](tests) | 本地模拟模型、离线示例和回归用例 |
| [KEEWORK.json](KEEWORK.json)、[KEEWORK.pub](KEEWORK.pub)、[verify.cjs](verify.cjs) | 文件清单、Ed25519 公钥与只读校验器 |
| [docs/runtime.md](docs/runtime.md) | 运行时接入、工具、分工与数据边界 |

| 不包含 | 说明 |
| --- | --- |
| 桌面与移动界面 | 桌面工作台、手机配对与原生客户端不在本仓库 |
| 云服务 | 账号、计费、模型网关与托管接口不在本仓库 |
| 发布与安装 | 签名安装包、自动更新与部署脚本不在本仓库 |
| 私有资料 | 用户会话、内部配置、密钥与真实工作区不在本仓库 |
| 预编译运行库与模型 | 仅提供核心源码；Go、Python、Node.js 及可选命令行程序由使用者自行取得 |

## 核心能力

| 能力 | 你能得到什么 |
| --- | --- |
| **任务协调** | 单写入的 Go 核心按项目保存任务、分工、预算与调用台账，支持新建、接受、拒绝、重试、停止与恢复 |
| **多角色协作** | 任务可拆给多个角色成员，支持前置依赖、定向补充、验收后汇总，以及是否允许成员转交的开关 |
| **逐次写入审批** | JavaScript 运行时默认只提供只读工具；只有宿主传入 `approveWrite` 后才会提供 `Write` / `Edit`，且每次变更都要得到明确的 `true` |
| **幂等回执** | 每次提交带 `idempotency_key`。同一会话重试复用已保存的结果；相同编号对应不同内容会被拒绝，避免重复写入 |
| **工作区边界** | 工作区与状态目录必须是两个独立的本地绝对目录；拒绝越界路径、符号链接、多重硬链接、隐藏文件和敏感命名 |
| **中断与恢复** | 中断后停止后续派发，已经完成的写入保留；状态未知时先核对副作用，不凭猜测重放操作 |
| **模型由宿主注入** | `model({ messages, tools, signal, taskId })` 由宿主提供，本仓库不绑定具体模型或接口，数据去向由宿主决定 |
| **子任务与调度** | 运行时支持受限的 `Plan` / `Explore` 子任务与依赖批次；Go 核心支持调度检查、恢复查询与常驻小队 |
| **记忆与偏好** | Go 核心可按工作区保存偏好、角色、技能与笔记，并通过带 SQLite 的 Python 维护本地索引 |
| **用量与成本** | Go 核心按日记录调用、输入、输出与成本，提供价格预览及节省、压缩相关操作，供宿主展示与核对 |
| **来源与完整性** | 每个自有源码文件带来源编号；`KEEWORK.json` 列出 SHA-256，Ed25519 签名由 `verify.cjs` 只读核验 |

## 一分钟理解

```text
宿主进程（由你提供）
├─ model(...)             模型适配器，决定消息、工具与取消
├─ approveWrite(...)      写入审批，逐次返回是否允许
└─ 界面 / 账号 / 网关      不在本仓库
          │
          ▼
desktop/runtime（JavaScript）
会话 · 工具校验 · 工作区边界 · 子任务 · 回执
          │
          ▼
本地工作区 + 状态目录

Go 协调核心（desktop/core）
父进程 ── stdio JSON 行协议 ──► 项目 / 任务 / 分工 / 预算 / 记忆 / 调度 / 会话宿主
```

一个任务的最小流程：

```text
1. 宿主打开工作区与独立状态目录；
2. 宿主提供模型函数，按需提供写入审批；
3. 提交带 idempotency_key 的任务；
4. 运行时校验模型返回的工具调用：只读工具执行，写入逐次审批；
5. 返回结果、工具步骤与本轮经过写后核验的文件；重复提交复用同一份回执；
6. 中断或重启后，先查回执与文件，再决定下一步。
```

两个入口在本仓库中可分别运行；完整的 Keework 桌面端在它们之上提供桥接与界面。

## 先验真

本版 Ed25519 公钥指纹（SPKI SHA-256）：

```text
959c204d372688fbef4a8cd2dcbaf3fa2b8ce358ced70de75872a99b7824ce29
```

建议从独立可信渠道保存指纹与校验器，不要从待核验的陌生副本执行脚本。用可信的 `verify.cjs` 核对另一个已解压目录，校验器只读取文件：

```sh
node verify.cjs /path/to/clean-copy
```

对当前可信检出执行 `node verify.cjs` 可检查原始签名与文件清单。除仓库根目录的 Git 元数据外，增删文件、改动内容或替换公钥都会令核验失败。请把编译结果与测试数据放在源码目录之外。

清单与来源编号只用于离线核对，不报告使用者或设备信息。验证通过仅说明文件与此签名版本相符，不能判断其他作品的来源。

## 快速开始

### 环境要求

- **Node.js 22.13+**：JavaScript 运行时、示例与测试；使用 CommonJS 与 Node 内置模块，无需 `npm install`；
- **Go 1.25+**：编译协调核心；
- **带 SQLite 的 Python 3.12**：仅在 Go 核心的记忆相关测试与功能中使用；
- 运行示例与测试无需账号、模型或 API Key。

### 运行离线示例

```sh
node examples/offline.js
node --test tests/*.test.js
```

离线示例会在临时目录中创建一份笔记。注入的示例函数先请求读取笔记，再申请生成报告，宿主只批准 `report.md` 这一个文件。示例打印报告，验证重复提交复用回执，并清理临时目录；整个过程不需要联网。更多细节见[运行说明](docs/runtime.md)。

### 运行协调核心

Windows PowerShell（在仓库根目录执行）：

```powershell
$env:KEEWORK_MEMORY_PYTHON = (Get-Command python).Source
go -C desktop/core test -count=1 ./...
go -C desktop/core vet ./...
go -C desktop/core build -trimpath -o "$env:TEMP/keework-core.exe" .
& "$env:TEMP/keework-core.exe" --provenance
```

macOS / Linux：

```sh
KEEWORK_MEMORY_PYTHON=python3 go -C desktop/core test -count=1 ./...
go -C desktop/core vet ./...
go -C desktop/core build -trimpath -o /tmp/keework-core .
/tmp/keework-core --provenance
```

编译结果带有版本与来源编号。标准输入模式下可用 `framework.info` 查询；同一份公开标识也可通过 `require('./desktop/runtime').provenance` 读取。

## 最小接入

```js
const { openWorkspace } = require('./desktop/runtime');

async function summarize(workspace, state) {
  const agent = await openWorkspace({
    workspace, state,
    model({ messages }) {
      const last = messages.at(-1);
      if (last.role === 'user') {
        return { calls: [{ name: 'Read', input: { file_path: 'notes.txt' } }] };
      }
      return { text: last.content || '没有可展示的内容' };
    }
  });
  const session = await agent.createSession();
  return agent.run(session.id, { text: '读取笔记', idempotency_key: 'example-1' });
}
```

`workspace` 是已存在的本地项目绝对目录；`state` 是专用的本地状态目录，父目录须已存在，两者不能重叠。状态目录中按工作区路径分别保存回执与会话，消息、工具参数和结果以明文保存在本机。请将状态目录置于版本控制之外，并由同一个进程管理。处理不受信任的项目时，使用受限操作系统用户或隔离环境，避免其他程序在运行期间替换工作区路径。

写入能力默认关闭。只有传入 `approveWrite` 后才会提供 `Write` / `Edit`，且每次变更都要得到明确的布尔值 `true`。工具、子任务、回执与错误语义见[运行说明](docs/runtime.md)。

## 仓库地图

```text
Keework-Agent-Runtime/
├── desktop/core/                Go 单写入协调核心与回归用例
├── desktop/runtime/             JavaScript 本地执行器
│   └── scheduling/              第三方调度片段，随附各自许可
├── docs/runtime.md              运行时接入、工具与分工说明
├── docs/images/badges/          README 使用的自包含徽标
├── examples/offline.js          不联网的完整任务示例
├── tests/                       Node.js 回归用例
├── KEEWORK.json / .sig / .pub   签名清单与公钥
├── provenance.json              版本与来源标识
├── verify.cjs                   只读校验器
├── LICENSE.md                   Keework Open Source License
└── THIRD_PARTY.md               第三方代码与许可
```

## 相关文档

| 文档 | 内容 |
| --- | --- |
| [docs/runtime.md](docs/runtime.md) | 本地任务运行时：接入、调用回执、工具、分工与数据边界 |
| [LICENSE.md](LICENSE.md) | Keework Open Source License：Apache 2.0 与附加条件 |
| [Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0) | 基础许可全文 |
| [THIRD_PARTY.md](THIRD_PARTY.md) | 第三方代码、来源与许可 |
| [KEEWORK.json](KEEWORK.json) | 受签名保护的文件清单与 SHA-256 |
| [provenance.json](provenance.json) | 产品、版本、许可与来源编号 |
| [keeworkai.com](https://keeworkai.com/) | 完整 Keework 产品与下载 |

## 参与开发

- **维护状态**：本版已被淘汰，不再作为主线维护；仓库保留供参考与自取。
- **问题与建议**：可在 [Issues](https://github.com/orlando3535/Keework-Agent-Runtime/issues) 提交缺陷、文档或使用问题。请勿包含密钥、会话内容、客户资料或其他敏感信息。
- **Pull Request**：仍可提交修正、测试与文档改进；本版不再作为主线维护，不保证合并或跟进。
- **贡献许可**：提交贡献即表示你同意贡献代码按项目维护者的开源许可分发，并可用于商业用途，包括 Keework 的商业服务；详见 [LICENSE.md](LICENSE.md) 第 2 条。
- **商业授权**：如涉及多租户 SaaS 服务，或 Keework LOGO、版权信息的例外使用，请联系维护者。

## 许可证

Keework Framework 依据 **[Keework Open Source License](./LICENSE.md)** 授权：以 Apache License 2.0 为基础，附加以下条件：

- **允许商业化**：可作为其他应用的后端服务，或作为企业应用开发平台交付；
- **多租户 SaaS**：使用 Keework Framework 源码运营与 Keework 类似的多租户 SaaS 服务，须事先联系维护者取得商业授权；
- **标识与版权**：使用 Keework Framework 时，不得移除或修改 Keework 控制台中的 Keework LOGO 或版权信息；
- **贡献者条款**：提交贡献即表示同意贡献代码可按维护者调整的开源许可分发，并可用于商业用途，包括 Keework 的商业服务；
- **第三方材料**：按各自许可处理，见[第三方声明](THIRD_PARTY.md)。

除上述附加条件外，其余权利与限制遵循 Apache License 2.0。商业授权请联系维护者：[orlando3535/Keework-Agent-Runtime](https://github.com/orlando3535/Keework-Agent-Runtime)。

---

**Powered by Keework Framework** · 官方仓库：[orlando3535/Keework-Agent-Runtime](https://github.com/orlando3535/Keework-Agent-Runtime)
