---
title: 模型网关
description: 连接模型提供商、原生协议流式转发并查看模型价格。
category: settings
order: 70
routes:
  - /settings/gateway
---

模型网关将工作区连接到一个或多个上游模型提供商。AI 功能和编程代理统一通过网关访问模型，不直接持有提供商密钥。

没有提供商的工作区不提供 AI 能力。平台不会回退使用实例级凭据。

## 添加提供商

打开 **设置 › 模型网关**，选择 **添加提供商**。

1. 输入便于团队识别的名称。
2. 选择后端预设（`openai`、`anthropic`、`gemini`、`deepseek`、`openrouter`、`groq`、`ollama` 或 `custom`）。
3. 可选：设置路由标识（Slug，例如 `deepseek` 或 `claude`）。留空时根据名称自动生成。
4. 输入 API 密钥。本地后端（如 Ollama）不需要密钥。
5. 检查或自定义各协议接口地址（`Chat URL`、`Responses URL`、`Anthropic URL`、`Gemini URL`）。当四个地址都留空时，内置预设会自动填充默认地址；`custom` 预设必须显式填写至少一个协议地址。
6. 可选：通过 `Headers JSON` 添加自定义上游 HTTP 请求头（JSON 对象）。
7. 从提供商加载模型列表，选择默认模型与可选的廉价模型，然后点击 **保存**。

工作区的第一个提供商自动成为默认提供商。

## 多提供商路由

工作区可以同时配置多个提供商，并按请求灵活路由：

- **默认提供商**：请求使用裸模型名（如 `gpt-4o`）时，路由到工作区默认提供商。
- **路由标识前缀（`provider/model`）**：在模型名前加上提供商 Slug（例如 `deepseek/deepseek-chat` 或 `anthropic/claude-sonnet-4-6`）。网关在当前工作区内按 Slug 匹配提供商，剥离前缀后将真实模型名转发给上游。
- **显式选择器**：在任意代理路由上附加 `?provider=<id>` 直接指定目标提供商。

在 Gemini 路由中，可使用 `/v1beta/models/<slug>/<model>:generateContent` 或 `:streamGenerateContent?alt=sse` 指定提供商。

## 原生流式透传与翻译回退

当目标提供商配置了对应的协议地址时，网关直接走原生流式透传快路径：

- `POST /v1/chat/completions` → `Chat URL`
- `POST /v1/responses` → `Responses URL`（若仅配置了 `Chat URL`，则自动回退到 Chat 协议翻译）
- `POST /v1/messages` → `Anthropic URL`（若仅配置了 `Chat URL`，则自动回退到 Chat 协议翻译）
- `POST /v1beta/models/{model}:generateContent` 与 `:streamGenerateContent` → `Gemini URL`（若仅配置了 `Chat URL`，则自动回退到 Chat 协议翻译）

原生透传直接流式转发字节，不缓冲也不破坏厂商原生字段（如 `thinking`、`reasoning`、`cache_control`、`thinkingConfig`）。若提供商既无原生协议地址也无 `Chat URL`，网关将直接返回 HTTP 400 拒绝请求。

## 测试与管理提供商

在提供商旁选择 **测试**，向后端发送一次轻量连通性校验：

- **OK**：密钥、接口地址和模型配置正常。
- **错误**：展示上游返回的具体错误信息。

点击 **设为默认** 可切换工作区默认提供商。删除当前默认提供商前，请先指定其他提供商为默认。

## 模型价格

**模型价格** 列表以只读方式展示来自 `models.dev` 数据集（`https://models.dev/api.json`）的每百万 token 费率。

- 网关每 24 小时自动刷新一次定价数据，离线时使用内置种子数据。
- 定价按提供商维度区分；推理 token 按输出费率计费。
- 开启计费时，未收录或缺少公开价格的模型将被拒绝调用。

## 虚拟密钥与用量计量

所有代理路由均支持工作区令牌与虚拟密钥（`sk-octarq-...`），可通过 `Authorization: Bearer`、`x-api-key`、`x-goog-api-key` 或 `?key=` 传入。

- 虚拟密钥在发起任何上游请求前都会经过账本预检：账户暂停或预算耗尽返回 HTTP 402，模型不在允许列表返回 HTTP 403。
- 虚拟密钥凭据在转发前会被彻底剥离，上游仅收到工作区密库中封装的真实提供商密钥。
- 收到 2xx 响应并完成流式传输后，网关从响应体或 SSE 流中嗅探并记录归一化 token 用量（输入、输出、缓存读取、缓存写入、推理）。

## 编程代理接入

### OpenAI 兼容代理（Cline、aider、OpenAI SDK）

1. 将 **Base URL** 设为 `<工作区地址>/v1`。
2. 将 **API key** 设为工作区令牌或虚拟密钥。
3. 代理通过 `GET /v1/models` 获取模型列表，并向 `POST /v1/chat/completions` 发送请求。

### Codex

Codex 使用 `/v1/responses`。编辑 `~/.codex/config.toml`：

```toml
model = "<模型名或 slug/模型名>"
model_provider = "octarq"

[model_providers.octarq]
name = "octarq"
base_url = "<工作区地址>/v1"
env_key = "OCTARQ_TOKEN"
wire_api = "responses"
```

启动 Codex 前设置环境变量 `OCTARQ_TOKEN`。

### Claude Code

Claude Code 使用 `/v1/messages`。设置以下环境变量：

1. `ANTHROPIC_BASE_URL`：`<工作区地址>`
2. `ANTHROPIC_AUTH_TOKEN`：工作区令牌或虚拟密钥
3. `ANTHROPIC_MODEL`：工作区提供的模型名或 `<slug>/<model>`

### opencode

执行 `opencode auth login <工作区地址>`（或先导出 `OCTARQ_TOKEN`）。opencode 会自动读取 `/.well-known/opencode` 并加载 `/v1/opencode/config`。添加新模型后执行 `opencode reload` 即可刷新列表。

### Gemini CLI

在 `~/.gemini/settings.json` 中添加 `{ "security": { "auth": { "selectedType": "gemini-api-key" } } }`，并设置：

1. `GOOGLE_GEMINI_BASE_URL`：`<工作区地址>`
2. `GEMINI_API_KEY`：工作区令牌或虚拟密钥

运行 `gemini -p "hello"` 验证连接。

## 访问权限

模型网关设置页面仅限工作区管理员访问。普通成员无法读取或修改提供商凭据。
