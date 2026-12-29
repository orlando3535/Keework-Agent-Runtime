# 本地任务运行时

在仓库根目录使用 Node.js 22.13 或更高版本。运行时使用 CommonJS 和 Node 内置模块，无需安装依赖。

```sh
node examples/offline.js
node --test tests/*.test.js
```

[离线示例](../examples/offline.js)在临时目录中创建一份笔记。注入的示例函数先请求读取笔记，再申请生成报告。宿主只批准这一个文件。示例打印报告、验证重复提交复用回执，并清理临时目录。整个过程不需要联网。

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

`workspace` 是已存在的本地项目绝对目录。`state` 是专用的本地状态目录，父目录须已存在。两者不能重叠。选择一个只含可向模型展示的资料的工作区。运行时在状态目录中按工作区路径分别保存回执与会话，消息、工具参数和结果以明文保存在本机。请将状态目录置于版本控制之外，并由同一个进程管理。处理不受信任的项目时，使用受限操作系统用户或隔离环境，避免其他程序在运行期间替换工作区路径。

## 调用及回执

| 方法 | 行为 |
| --- | --- |
| `createSession()`、`listSessions()` | 新建会话，或枚举当前工作区已有会话。保存 `id` 以便重启后查询。 |
| `submit(id, body)` | 取得已落盘的用户消息回执 `{id}`。执行仍可能进行中。 |
| `wait(id, promptId)` | 等待这一轮，或读取已经保存的结果。 |
| `run(id, body)` | 依次调用 `submit` 和 `wait`，适合不需要中途操作的请求。 |
| `interrupt(id)` | 请求停止当前轮并等待其结束。已完成的写入会保留。 |
| `history(id)` | 读取主会话消息和子任务记录的副本，包含工具输入与输出。 |

每次提交都需提供 `text` 和 `idempotency_key`。同一会话内重试须保持请求和编号一致。正文或计划发生变化时使用新编号。相同编号对应不同内容，或上次提交只留下预留记录时，调用会抛出 `status: 409` 的错误。请先查历史和实际文件。运行中补充要求使用 `submit(id, {text, idempotency_key, steer: true, promptId})`，其中 `promptId` 为原始消息回执编号。

结果中的 `status` 为 `completed`、`stopped`、`error` 或 `unconfirmed`。前者表示模型已给出最终文字答复。每项工具是否成功另看 `steps`。`files` 记录本轮经过写后核验的文件路径及当时的字节数。结果未知时，核实已产生的副作用后再决定下一步。

## 模型函数和文件工具

`model({messages, tools, signal, taskId})` 可以返回普通对象或 Promise。`messages` 包括用户正文、助手答复和工具结果。历史中的工具参数位于 `tool_calls[].function.arguments`，采用 JSON 字符串。`tools` 是本次允许的函数定义，`signal` 可用于响应取消。子任务另有 `taskId`。模型适配器由宿主提供，能接触收到的内容。请根据实际授权控制其数据去向。

模型每次返回一段非空文字 `{text}` 或一批完整调用 `{calls: [{name, input}]}`。每个调用也可以带唯一的 `id`。无须解析文字中的命令。默认提供 `Read` 与 `Task`。传入 `approveWrite({path, operation, previous, content, signal})` 后才会提供 `Write` 与 `Edit`，且每次变更均须得到明确的布尔值 `true`。

- `Read` 按 UTF-8 读取。`file_path` 使用工作区相对路径和正斜杠，`offset`、`limit` 以行为单位，从第 1 行开始。
- `Write` 使用 `file_path` 和 `content` 创建新文件。已存在的目标不会被覆盖。
- `Edit` 需要 `file_path`、`old_string` 和 `new_string`。出现多个匹配时需完善上下文，或明确提供 `replace_all: true`。
- `Task` 需要 `description`、`prompt` 和 `subagent_type`。`Plan` 仅处理任务描述。`Explore` 最多读取六次文件。子任务不能写入或继续分派。

文件大小上限为 4 MiB。工具拒绝越界路径、符号链接、多重硬链接、隐藏文件以及若干敏感命名。文件名过滤无法判断实际内容。一次提交可选传 `project_focus` 来生成有上限的文件名索引。`contextBytes` 是打开工作区时指定的上下文预算，默认 128 KiB。为保留最新操作及本轮更正，实际输入可以超过此预算。

## 显式分工

提交时可附加 `teamPlan`，包含 2 至 4 个分析任务。每项提供 `id`、`role: 'Plan'`、`title`、`scope`、`check` 与 `dependsOn`。依赖写任务编号数组。运行时先检查重复、缺失与循环依赖，再并行执行互相独立的任务。后续任务仅接收前置任务已确认的结果。发生中断或更正后不继续派发旧计划。

核心执行循环见 [keework-source.js](../desktop/runtime/keework-source.js)，文件操作见 [source-tools.js](../desktop/runtime/source-tools.js)，会话排队见 [sessions.js](../desktop/runtime/sessions.js)。[调度目录](../desktop/runtime/scheduling/)内的第三方移植代码随附各自许可和声明，适用其原许可。
