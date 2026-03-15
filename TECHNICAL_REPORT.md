# gorge-mailer 技术报告

## 1. 概述

gorge-mailer 是 Gorge 平台中的独立邮件投递微服务，为 Phorge（Phabricator 社区维护分支）提供邮件发送能力。

该服务的核心目标是将 Phorge PHP 端的 MetaMTA 适配层（`PhabricatorMailAdapter` 及其子类 `PhabricatorMailSMTPAdapter`、`PhabricatorMailSendGridAdapter`、`PhabricatorMailAmazonSESAdapter` 等）抽取为独立的 Go HTTP 微服务。Go 实现通过适配器模式统一了 7 种邮件提供商的发送接口，并通过优先级调度器实现了多通道自动故障转移。全部提供商的协议对接均为手工实现，不依赖任何第三方邮件 SDK。

## 2. 设计动机

### 2.1 原有方案的问题

Phorge 的邮件发送功能嵌入在 PHP 应用中：

1. **适配器分散**：每种邮件提供商对应一个独立的 PHP 类（`PhabricatorMailSMTPAdapter`、`PhabricatorMailSendGridAdapter` 等），配置方式、错误处理、重试逻辑各自独立，缺乏统一的管理和故障转移机制。
2. **PHP 进程模型限制**：邮件发送在 PHP 请求生命周期内同步执行。大附件邮件或 SMTP 超时会阻塞 PHP-FPM 进程，影响其他请求的处理。
3. **重 SDK 依赖**：部分提供商需要引入第三方 PHP 库（如 AWS SDK for PHP），增加了部署复杂度和依赖管理成本。
4. **部署耦合**：邮件发送功能与 Phorge PHP 应用绑定在同一部署单元中，无法根据邮件发送负载独立扩缩容。
5. **缺乏全局调度**：多 mailer 场景下没有统一的优先级调度和自动故障转移，需要手工切换。

### 2.2 gorge-mailer 的解决思路

将邮件发送抽取为独立的 Go HTTP 微服务：

- **统一适配器接口**：所有邮件提供商实现相同的 `Adapter` 接口，一个 `Send` 方法即可完成发送，屏蔽了协议差异。
- **优先级自动故障转移**：`Dispatcher` 按优先级排序所有适配器，发送失败自动尝试下一个，无需人工干预。
- **零第三方 SDK**：SES 的 SigV4 签名、SendGrid/Mailgun/Postmark 的 REST API 调用全部手工实现，仅依赖 Go 标准库和 Echo 框架。
- **独立部署**：作为独立容器运行，可根据邮件发送负载独立扩缩容，不依赖 PHP 运行时。
- **异步解耦**：Phorge PHP 端通过 HTTP 调用 gorge-mailer，邮件发送不再阻塞 PHP-FPM 进程。

## 3. 系统架构

### 3.1 在 Gorge 平台中的位置

```
┌──────────────────────────────────────────────────┐
│                   Gorge 平台                      │
│                                                   │
│  ┌──────────┐  ┌──────────┐  ┌───────────────┐   │
│  │  Phorge  │  │  gorge-  │  │ 其他 Go 服务   │   │
│  │  (PHP)   │  │  worker  │  │               │   │
│  └────┬─────┘  └────┬─────┘  └───────┬───────┘   │
│       │              │                │           │
│       └──────────────┼────────────────┘           │
│                      │                            │
│                      ▼                            │
│          ┌───────────────────────┐                │
│          │    gorge-mailer      │                │
│          │    :8110             │                │
│          │                     │                │
│          │    Token Auth       │                │
│          │    Dispatcher       │                │
│          │    ┌─────────────┐  │                │
│          │    │  Adapter[]  │  │                │
│          │    └──┬──┬──┬──┘  │                │
│          └───────┼──┼──┼─────┘                │
│                  │  │  │                        │
│          ┌───────┘  │  └───────┐                │
│          ▼          ▼          ▼                │
│        SMTP     SES/SG     Mailgun/PM           │
│                                                   │
│          纯发送服务，无外部存储依赖                  │
└──────────────────────────────────────────────────┘
```

### 3.2 模块划分

项目采用 Go 标准布局，分为三个内部模块：

| 模块 | 路径 | 职责 |
|---|---|---|
| config | `internal/config/` | 多源配置加载（文件、JSON 环境变量、单 mailer 环境变量） |
| mailer | `internal/mailer/` | 适配器接口、7 种适配器实现、优先级调度器、MIME 构建 |
| httpapi | `internal/httpapi/` | HTTP 路由注册、Token 认证中间件与请求处理 |

入口程序 `cmd/server/main.go` 负责串联三个模块：加载配置 -> 初始化 Dispatcher -> 启动 HTTP 服务。

### 3.3 请求处理流水线

一个邮件发送请求经过的完整处理链路：

```
客户端请求 POST /api/mailer/send
       │
       ▼
┌─ Echo 框架层 ─────────────────────────────────┐
│  RequestLogger  记录请求日志                     │
│       │                                        │
│       ▼                                        │
│  Recover        捕获 panic，防止进程崩溃          │
│       │                                        │
│       ▼                                        │
│  BodyLimit      拒绝超过 10MB 的请求体            │
└───────┼────────────────────────────────────────┘
        │
        ▼
┌─ 路由组 /api/mailer ─────────────────────────┐
│  tokenAuth       校验 X-Service-Token          │
│       │                                        │
│       ▼                                        │
│  send Handler    绑定 JSON → 参数校验            │
│       │          → body 截断 → 调用 Dispatcher   │
└───────┼────────────────────────────────────────┘
        │
        ▼
┌─ Dispatcher 层 ─────────────────────────────┐
│  按 priority 降序遍历适配器                     │
│       │                                       │
│       ▼                                       │
│  Adapter.Send(msg)                            │
│  成功 → 返回 SendResult                        │
│  失败 → PermanentError? 中止 : 尝试下一个       │
└───────┼───────────────────────────────────────┘
        │
        ▼
  SMTP / SES / SendGrid / Mailgun / Postmark
        │
        ▼
  APIResponse{Data: SendResult} 返回客户端
```

## 4. 核心实现分析

### 4.1 配置层

配置模块位于 `internal/config/config.go`，支持三种配置来源。

#### 4.1.1 三重配置模式

**配置文件模式**（`LoadFromFile`）：

环境变量 `MAILER_CONFIG_FILE` 指向一个 JSON 文件，文件内容为完整的 `Config` 结构体。适合需要版本管理配置的生产部署。

```go
func LoadFromFile(path string) (*Config, error) {
    data, err := os.ReadFile(path)
    cfg := &Config{
        ListenAddr:   ":8110",
        ServiceToken: envStr("SERVICE_TOKEN", ""),
        MaxRetries:   250,
        RetryWaitSec: 15,
        BodyLimit:    524288,
    }
    if err := json.Unmarshal(data, cfg); err != nil {
        return nil, err
    }
    return cfg, nil
}
```

文件模式的默认值与环境变量模式一致，JSON 字段覆盖默认值，`SERVICE_TOKEN` 仍从环境变量读取（敏感信息不放入配置文件）。

**JSON 环境变量模式**（`MAILER_CONFIG`）：

将完整的 mailer 配置数组放入环境变量 `MAILER_CONFIG`，适合 Docker Compose 等容器编排场景。

**单 mailer 环境变量模式**（`buildMailerFromEnv`）：

通过 `MAILER_TYPE` 指定类型，各提供商的参数通过独立的环境变量传入。适合最简单的单提供商部署。

```go
func buildMailerFromEnv() []MailerSpec {
    t := envStr("MAILER_TYPE", "")
    if t == "" {
        return nil
    }
    spec := MailerSpec{
        Key:     envStr("MAILER_KEY", "default"),
        Type:    t,
        Options: make(map[string]string),
    }
    for _, kv := range [][2]string{
        {"host", "SMTP_HOST"},
        {"port", "SMTP_PORT"},
        // ...
    } {
        if v := os.Getenv(kv[1]); v != "" {
            spec.Options[kv[0]] = v
        }
    }
    return []MailerSpec{spec}
}
```

环境变量名到 Options key 的映射表覆盖了所有提供商的参数。未设置的环境变量不会写入 Options，由各适配器自行处理缺失参数（使用默认值或返回错误）。

#### 4.1.2 统一的 MailerSpec 结构

```go
type MailerSpec struct {
    Key      string            `json:"key"`
    Type     string            `json:"type"`
    Priority int               `json:"priority,omitempty"`
    Options  map[string]string `json:"options,omitempty"`
}
```

所有配置来源最终统一为 `[]MailerSpec`。`Options` 使用 `map[string]string` 而非特定结构体，使得新增提供商无需修改配置层——只需在适配器工厂中添加新的 case。

### 4.2 适配器接口

适配器接口位于 `internal/mailer/adapter.go`，定义了极简的抽象：

```go
type Adapter interface {
    Type() string
    Send(msg *EmailMessage) (messageID string, err error)
}
```

仅两个方法：`Type()` 返回适配器类型标识（用于日志和状态查询），`Send()` 执行实际发送并返回消息 ID。这种最小化接口设计使得添加新的邮件提供商只需实现这两个方法。

工厂函数 `NewAdapter()` 根据 `spec.Type` 做 switch 分发：

```go
func NewAdapter(spec config.MailerSpec) (Adapter, error) {
    switch spec.Type {
    case "smtp":     return newSMTPAdapter(spec.Options)
    case "sendmail": return newSendmailAdapter(spec.Options)
    case "ses":      return newSESAdapter(spec.Options)
    case "sendgrid": return newSendGridAdapter(spec.Options)
    case "mailgun":  return newMailgunAdapter(spec.Options)
    case "postmark": return newPostmarkAdapter(spec.Options)
    case "test":     return newTestAdapter()
    default:         return nil, fmt.Errorf("unknown mailer type: %s", spec.Type)
    }
}
```

### 4.3 消息模型

消息模型位于 `internal/mailer/message.go`，定义了统一的邮件结构：

```go
type EmailMessage struct {
    From        Address      `json:"from"`
    ReplyTo     *Address     `json:"replyTo,omitempty"`
    To          []Address    `json:"to"`
    CC          []Address    `json:"cc,omitempty"`
    Subject     string       `json:"subject"`
    TextBody    string       `json:"textBody,omitempty"`
    HTMLBody    string       `json:"htmlBody,omitempty"`
    Headers     []Header     `json:"headers,omitempty"`
    Attachments []Attachment `json:"attachments,omitempty"`
}
```

设计要点：

- **ReplyTo 为指针**：区分"未设置"和"设置为空"。`nil` 表示不添加 Reply-To 头，非 nil 则添加。
- **Headers 为有序数组**：保持自定义头的插入顺序。如果使用 map 则顺序不确定，可能影响部分对头部顺序敏感的系统。
- **附件 Data 为 base64 字符串**：JSON 传输友好，SMTP 适配器直接使用，其他 API 适配器按需解码。

### 4.4 优先级调度器

调度器位于 `internal/mailer/dispatch.go`，是整个系统的核心组件。

#### 4.4.1 初始化与排序

```go
func NewDispatcher(specs []config.MailerSpec) (*Dispatcher, error) {
    adapters := make([]namedAdapter, 0, len(specs))
    nextPriority := -1
    for _, spec := range specs {
        a, err := NewAdapter(spec)
        if err != nil {
            return nil, fmt.Errorf("mailer %q: %w", spec.Key, err)
        }
        pri := spec.Priority
        if pri == 0 {
            pri = nextPriority
            nextPriority--
        }
        adapters = append(adapters, namedAdapter{
            key: spec.Key, priority: pri, adapter: a,
        })
    }
    sort.Slice(adapters, func(i, j int) bool {
        return adapters[i].priority > adapters[j].priority
    })
    return &Dispatcher{adapters: adapters}, nil
}
```

初始化逻辑：

1. 遍历所有 `MailerSpec`，通过工厂函数创建适配器实例。任一适配器初始化失败，整个 Dispatcher 创建失败。
2. 未设置 `Priority`（值为 0）的适配器自动分配递减的负数优先级（-1, -2, ...），保证按声明顺序排列。
3. 所有适配器按 `priority` 降序排列——priority 值越大越优先尝试。

#### 4.4.2 发送与故障转移

```go
func (d *Dispatcher) Send(msg *EmailMessage) (*SendResult, error) {
    if len(d.adapters) == 0 {
        return nil, fmt.Errorf("no mailers configured")
    }
    var lastErr error
    for _, na := range d.adapters {
        messageID, err := na.adapter.Send(msg)
        if err == nil {
            return &SendResult{MailerKey: na.key, MessageID: messageID}, nil
        }
        log.Printf("[mailer] %s (%s) failed: %v", na.key, na.adapter.Type(), err)
        if _, ok := err.(*PermanentError); ok {
            return nil, err
        }
        lastErr = err
    }
    return nil, fmt.Errorf("all mailers failed, last error: %w", lastErr)
}
```

故障转移策略：

- **顺序尝试**：按优先级从高到低逐一尝试。第一个成功的适配器返回结果，后续适配器不再调用。
- **失败日志**：每个失败的适配器都会记录日志，包含 key、type 和错误信息，便于事后排查。
- **PermanentError 短路**：如果适配器返回 `PermanentError`（不可恢复的错误，如参数无效），调度器立即终止，不再尝试后续适配器。这避免了对注定失败的请求浪费资源。
- **全部失败**：所有适配器都失败时，返回最后一个错误，通过 `%w` 包装保留原始错误信息。

#### 4.4.3 指定 mailer 发送

```go
func (d *Dispatcher) SendWith(msg *EmailMessage, mailerKeys []string) (*SendResult, error) {
    if len(mailerKeys) == 0 {
        return d.Send(msg)
    }
    keySet := make(map[string]bool, len(mailerKeys))
    for _, k := range mailerKeys {
        keySet[k] = true
    }
    var lastErr error
    for _, na := range d.adapters {
        if !keySet[na.key] {
            continue
        }
        // 尝试发送...
    }
    // ...
}
```

`SendWith` 允许调用方指定使用哪些 mailer，仍按优先级顺序在指定子集中尝试。`mailerKeys` 为空时退化为 `Send`。这对应 Phorge PHP 端 MetaMTA 的"指定 mailer"功能——某些邮件类型可能需要通过特定的提供商发送。

### 4.5 SMTP 适配器

SMTP 适配器位于 `internal/mailer/smtp.go`，是最复杂的适配器实现，包含完整的 MIME 构建和 TLS 连接管理。

#### 4.5.1 连接模式

```go
func (a *smtpAdapter) Send(msg *EmailMessage) (string, error) {
    addr := net.JoinHostPort(a.host, strconv.Itoa(a.port))
    raw := buildMIME(msg)
    // ...
    switch a.protocol {
    case "ssl", "tls":
        return "", a.sendTLS(addr, auth, msg.From.Address, recipients, raw)
    default:
        return "", smtp.SendMail(addr, auth, msg.From.Address, recipients, raw)
    }
}
```

支持三种连接模式：

- **明文/STARTTLS**（默认）：使用标准库 `smtp.SendMail`，该函数会自动尝试 STARTTLS 升级。
- **TLS/SSL 直连**：通过 `tls.Dial` 建立加密连接后创建 SMTP 客户端，适合端口 465 等要求直接 TLS 的服务器。

`sendTLS` 方法完整实现了 TLS 模式下的 SMTP 会话流程：TLS 握手 -> Auth -> MAIL FROM -> RCPT TO -> DATA -> QUIT。

#### 4.5.2 MIME 构建

`buildMIME()` 函数手工构建符合 RFC 2045/2046 的 MIME 格式，处理三种内容场景：

**纯文本**（无 HTML，无附件）：

```
Content-Type: text/plain; charset=utf-8
Content-Transfer-Encoding: base64

<base64 encoded text>
```

**HTML + 文本**（无附件）：

```
Content-Type: multipart/alternative; boundary="..."

--boundary
Content-Type: text/plain; charset=utf-8
Content-Transfer-Encoding: base64

<base64 encoded text>
--boundary
Content-Type: text/html; charset=utf-8
Content-Transfer-Encoding: base64

<base64 encoded html>
--boundary--
```

**含附件**：

```
Content-Type: multipart/mixed; boundary="..."

--boundary
Content-Type: multipart/alternative; boundary="..._alt"
  (文本和 HTML 部分)
--boundary
Content-Type: application/octet-stream; name="file.pdf"
Content-Disposition: attachment; filename="file.pdf"
Content-Transfer-Encoding: base64

<base64 encoded attachment>
--boundary--
```

设计要点：

- **base64 编码正文**：统一使用 base64 编码文本和 HTML 正文，避免长行折叠和特殊字符转义的复杂性。
- **boundary 随机生成**：使用 `crypto/rand` 生成 16 字节随机 hex 字符串作为 MIME boundary 的一部分，前缀 `----=_PhorgeMailer_` 便于调试识别。
- **UTF-8 Q 编码**：Subject 和包含显示名的地址使用 `mime.QEncoding.Encode("utf-8", ...)` 编码，正确处理非 ASCII 字符。
- **头部注入防护**：`sanitizeHeaderValue()` 去除自定义头的 `\r` 和 `\n`，防止 SMTP 头注入攻击。

### 4.6 Sendmail 适配器

Sendmail 适配器位于 `internal/mailer/sendmail.go`，通过本地 `sendmail` 命令发送邮件：

```go
func (a *sendmailAdapter) Send(msg *EmailMessage) (string, error) {
    args := append([]string{"-oi", "-f", msg.From.Address, "--"}, recipients...)
    cmd := exec.Command(a.path, args...)
    cmd.Stdin = bytes.NewReader(buildMIME(msg))
    output, err := cmd.CombinedOutput()
    // ...
}
```

命令参数说明：

- `-oi`：防止以单独一行的 `.` 作为消息结束标记（保证邮件正文中的 `.` 不会意外截断）
- `-f`：设置信封发件人地址
- `--`：参数分隔符，防止收件人地址被误解为命令行选项

复用 SMTP 适配器的 `buildMIME()` 构建 MIME 格式，通过 stdin 传入 sendmail 进程。

### 4.7 Amazon SES 适配器

SES 适配器位于 `internal/mailer/ses.go`，手工实现了 AWS SigV4 签名，不依赖 AWS SDK。

#### 4.7.1 请求构建

使用 `SendRawEmail` API 操作，将完整的 MIME 邮件作为 base64 编码的 `RawMessage.Data` 发送。收件人通过 `Destinations.member.N` 参数传递。

#### 4.7.2 SigV4 签名

```go
func (a *sesAdapter) signV4(req *http.Request, payload []byte, now time.Time) {
    service := "ses"
    datestamp := now.Format("20060102")
    amzdate := now.Format("20060102T150405Z")
    // ...
    canonicalRequest := strings.Join([]string{
        "POST", "/", "",
        canonicalHeaders,
        signedHeaders,
        payloadHash,
    }, "\n")
    scope := fmt.Sprintf("%s/%s/%s/aws4_request", datestamp, a.region, service)
    stringToSign := fmt.Sprintf("AWS4-HMAC-SHA256\n%s\n%s\n%s",
        amzdate, scope, sha256Hex([]byte(canonicalRequest)))
    signingKey := deriveKey(a.secretKey, datestamp, a.region, service)
    signature := hmacSHA256Hex(signingKey, []byte(stringToSign))
    // ...
}
```

签名流程严格遵循 [AWS SigV4 规范](https://docs.aws.amazon.com/general/latest/gr/sigv4_signing.html)：

1. **规范请求构建**：方法 + 路径 + 查询字符串 + 规范头 + 签名头 + payload 哈希
2. **签名字符串构建**：算法 + 时间戳 + scope + 规范请求哈希
3. **签名密钥派生**：`deriveKey` 通过四轮 HMAC-SHA256 从 secret key 逐步派生 -> kDate -> kRegion -> kService -> kSigning
4. **Authorization 头设置**：`AWS4-HMAC-SHA256 Credential=.../Scope, SignedHeaders=..., Signature=...`

签名覆盖的头包括 `content-type`、`host`、`x-amz-date`。

### 4.8 SendGrid 适配器

SendGrid 适配器位于 `internal/mailer/sendgrid.go`，使用 SendGrid v3 Mail Send API：

```go
func (a *sendGridAdapter) Send(msg *EmailMessage) (string, error) {
    payload := a.buildPayload(msg)
    body, _ := json.Marshal(payload)
    req, _ := http.NewRequest("POST", "https://api.sendgrid.com/v3/mail/send", bytes.NewReader(body))
    req.Header.Set("Authorization", "Bearer "+a.apiKey)
    // ...
    messageID := resp.Header.Get("X-Message-Id")
    return messageID, nil
}
```

`buildPayload` 构建 SendGrid 特有的 JSON 格式：`personalizations` 数组包含收件人和自定义头，`content` 数组支持纯文本和 HTML 两种内容类型。消息 ID 从响应头 `X-Message-Id` 获取。

### 4.9 Mailgun 适配器

Mailgun 适配器位于 `internal/mailer/mailgun.go`，使用 Mailgun v2 Messages API：

```go
func (a *mailgunAdapter) Send(msg *EmailMessage) (string, error) {
    endpoint := fmt.Sprintf("https://%s/v2/%s/messages", a.apiHostname, a.domain)
    var buf bytes.Buffer
    w := multipart.NewWriter(&buf)
    _ = w.WriteField("from", formatAddr(msg.From))
    // ...
    req.SetBasicAuth("api", a.apiKey)
    // ...
}
```

与其他 API 适配器不同，Mailgun 使用 `multipart/form-data` 格式而非 JSON。自定义头通过 `h:` 前缀的字段传递（如 `h:Reply-To`）。附件需要先从 base64 解码再写入 form file 部分。认证使用 HTTP Basic Auth，用户名固定为 `api`。

### 4.10 Postmark 适配器

Postmark 适配器位于 `internal/mailer/postmark.go`，使用 Postmark Email API：

```go
func (a *postmarkAdapter) Send(msg *EmailMessage) (string, error) {
    payload := a.buildPayload(msg)
    body, _ := json.Marshal(payload)
    req, _ := http.NewRequest("POST", "https://api.postmarkapp.com/email", bytes.NewReader(body))
    req.Header.Set("X-Postmark-Server-Token", a.accessToken)
    // ...
}
```

Postmark 使用 `X-Postmark-Server-Token` 头进行认证。`buildPayload` 构建 Postmark 格式的 JSON，收件人通过逗号分隔的地址列表传递（通过 `joinAddrs` 辅助函数）。响应体包含 `MessageID` 和可能的 `ErrorCode`。

### 4.11 Test 适配器

Test 适配器位于 `internal/mailer/test.go`，用于开发和测试：

```go
type testAdapter struct {
    mu       sync.Mutex
    messages []*EmailMessage
    counter  int
}

func (a *testAdapter) Send(msg *EmailMessage) (string, error) {
    a.mu.Lock()
    defer a.mu.Unlock()
    a.counter++
    a.messages = append(a.messages, msg)
    return fmt.Sprintf("test-%d", a.counter), nil
}
```

设计要点：

- **线程安全**：使用 `sync.Mutex` 保护并发访问，支持并发测试场景。
- **消息录制**：所有发送的消息存储在内存切片中，通过 `Messages()` 方法可以查询已发送的消息，方便断言验证。
- **可重置**：`Reset()` 方法清空消息记录和计数器，支持多个测试用例间的状态隔离。
- **确定性 ID**：消息 ID 使用递增计数器（`test-1`, `test-2`, ...），便于测试断言。

### 4.12 HTTP 层

#### 4.12.1 路由设计

```go
func RegisterRoutes(e *echo.Echo, deps *Deps) {
    e.GET("/", healthPing())
    e.GET("/healthz", healthPing())

    g := e.Group("/api/mailer")
    g.Use(tokenAuth(deps))

    g.POST("/send", send(deps))
    g.GET("/mailers", listMailers(deps))
}
```

路由设计要点：

- **健康检查独立**：`/` 和 `/healthz` 不经过认证中间件，确保 Docker HEALTHCHECK 和负载均衡器的探测不受影响。
- **路由组中间件**：`tokenAuth` 作为 `/api/mailer` 路由组的中间件，仅对受保护端点生效。
- **POST 方法**：邮件发送使用 POST，因为请求体携带完整的邮件内容，不符合 GET 的幂等语义。

#### 4.12.2 认证中间件

```go
func tokenAuth(deps *Deps) echo.MiddlewareFunc {
    return func(next echo.HandlerFunc) echo.HandlerFunc {
        return func(c echo.Context) error {
            if deps.Token == "" {
                return next(c)
            }
            token := c.Request().Header.Get("X-Service-Token")
            if token == "" {
                token = c.QueryParam("token")
            }
            if token == "" || token != deps.Token {
                return c.JSON(http.StatusUnauthorized, &apiResponse{
                    Error: &apiError{Code: "ERR_UNAUTHORIZED", Message: "..."},
                })
            }
            return next(c)
        }
    }
}
```

设计要点：

- **可选认证**：当 `SERVICE_TOKEN` 环境变量为空时，中间件直接放行所有请求，适合开发和测试环境。
- **双通道获取**：支持 `X-Service-Token` 请求头和 `?token=` 查询参数两种方式。请求头适合服务间调用，查询参数适合调试。
- **值校验**：与 gorge-db-api 的仅检查存在性不同，gorge-mailer 同时检查 token 值是否匹配，提供更严格的访问控制。

#### 4.12.3 发送处理器

```go
func send(deps *Deps) echo.HandlerFunc {
    return func(c echo.Context) error {
        var req sendRequest
        if err := c.Bind(&req); err != nil {
            return respondErr(c, http.StatusBadRequest, "ERR_BAD_REQUEST", err.Error())
        }
        msg := &req.Message
        if msg.From.Address == "" { /* 400 */ }
        if len(msg.To) == 0     { /* 400 */ }
        if msg.Subject == ""    { /* 400 */ }

        if deps.BodyLimit > 0 {
            msg.TextBody = truncateUTF8(msg.TextBody, deps.BodyLimit)
            msg.HTMLBody = truncateUTF8(msg.HTMLBody, deps.BodyLimit)
        }

        result, err := deps.Dispatcher.SendWith(msg, req.MailerKeys)
        if err != nil {
            if _, ok := err.(*mailer.PermanentError); ok {
                return respondErr(c, http.StatusUnprocessableEntity, "ERR_PERMANENT_FAILURE", err.Error())
            }
            return respondErr(c, http.StatusBadGateway, "ERR_SEND_FAILED", err.Error())
        }
        return respondOK(c, result)
    }
}
```

处理流程：

1. **JSON 绑定**：将请求体解析为 `sendRequest`，包含 `EmailMessage` 和可选的 `mailerKeys`。
2. **参数校验**：检查必填字段——发件人地址、至少一个收件人、主题。
3. **Body 截断**：当配置了 `BodyLimit` 时，对文本和 HTML 正文进行 UTF-8 安全截断。
4. **调度发送**：调用 `Dispatcher.SendWith`，支持指定 mailer 或全部尝试。
5. **错误分级**：`PermanentError` 返回 422（不可处理的实体），其他失败返回 502（网关错误）。

#### 4.12.4 UTF-8 安全截断

```go
func truncateUTF8(s string, maxBytes int) string {
    if len(s) <= maxBytes {
        return s
    }
    for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
        maxBytes--
    }
    return s[:maxBytes]
}
```

截断时从目标位置向前回退，直到找到一个 UTF-8 字符的起始字节。这确保了截断后的字符串仍是合法的 UTF-8 序列——不会在多字节字符（如中文字符占 3 字节）中间截断。

### 4.13 应用生命周期

#### 4.13.1 启动顺序

```
MAILER_CONFIG_FILE? → LoadFromFile : LoadFromEnv
    → NewDispatcher(cfg.Mailers)
    → Echo + Logger + Recover + BodyLimit
    → RegisterRoutes
    → e.Start(cfg.ListenAddr)
```

启动流程是线性的：

1. 根据 `MAILER_CONFIG_FILE` 是否设置选择配置加载方式
2. 创建 Dispatcher（初始化所有适配器并按优先级排序）
3. 创建 Echo 实例，挂载全局中间件
4. 注册路由并启动 HTTP 服务

Dispatcher 在启动时完成所有适配器的初始化——如果某个适配器缺少必要参数（如 SendGrid 缺少 api-key），服务启动即失败，实现了 fail-fast 原则。

#### 4.13.2 关闭行为

使用 `e.Logger.Fatal(e.Start(addr))`，在 `e.Start` 返回错误时通过 `Fatal` 退出进程。Docker HEALTHCHECK 会在进程异常退出后触发容器重启。

## 5. 各适配器协议对照

| 适配器 | 协议 | 认证方式 | 请求格式 | 消息 ID 来源 |
|---|---|---|---|---|
| SMTP | SMTP + STARTTLS/TLS | PLAIN Auth | MIME (RFC 2045) | 无（返回空） |
| Sendmail | 本地进程 | 无 | MIME via stdin | 无 |
| SES | HTTPS POST | AWS SigV4 | URL-encoded (SendRawEmail) | XML 响应 `<MessageId>` |
| SendGrid | HTTPS POST | Bearer Token | JSON (v3 API) | 响应头 `X-Message-Id` |
| Mailgun | HTTPS POST | HTTP Basic Auth | multipart/form-data | JSON 响应 `id` |
| Postmark | HTTPS POST | X-Postmark-Server-Token | JSON | JSON 响应 `MessageID` |
| Test | 无 | 无 | 内存存储 | 递增计数器 `test-N` |

## 6. 与 PHP 原始实现的对应关系

| Go 实现 | PHP 原始实现 | 差异说明 |
|---|---|---|
| `Adapter` 接口 | `PhabricatorMailAdapter` | 接口简化为 `Type()` + `Send()`，PHP 版还包含配置管理方法 |
| `Dispatcher.Send()` | `PhabricatorMetaMTAMail::sendWithMailers()` | PHP 版在 MTA worker 中逐一尝试 mailer，Go 版抽象为独立的 Dispatcher |
| `smtpAdapter` | `PhabricatorMailSMTPAdapter` | 均使用 SMTP 协议，Go 版手工构建 MIME，PHP 版使用 PHPMailer 或 SwiftMailer |
| `sesAdapter` | `PhabricatorMailAmazonSESAdapter` | PHP 版使用 AWS SDK for PHP，Go 版手工实现 SigV4 签名 |
| `sendGridAdapter` | `PhabricatorMailSendGridAdapter` | 均使用 SendGrid v3 API |
| `mailgunAdapter` | `PhabricatorMailMailgunAdapter` | 均使用 Mailgun API |
| `postmarkAdapter` | `PhabricatorMailPostmarkAdapter` | 均使用 Postmark API |
| `sendmailAdapter` | `PhabricatorMailSendmailAdapter` | 均通过 sendmail 命令发送，参数一致（`-oi -f`） |
| `buildMIME()` | PHPMailer / SwiftMailer 内部 | Go 版完全手工构建 MIME，PHP 版依赖第三方库 |
| `PermanentError` | 异常类型判断 | Go 版通过类型断言区分永久/临时错误 |

## 7. 部署方案

### 7.1 Docker 镜像

采用多阶段构建：

- **构建阶段**：基于 `golang:1.26-alpine3.22`，使用 `CGO_ENABLED=0` 静态编译，`-ldflags="-s -w"` 去除调试信息和符号表以缩小二进制体积。
- **运行阶段**：基于 `alpine:3.20`，仅包含编译后的二进制和 CA 证书（CA 证书对 HTTPS 调用第三方邮件 API 必需）。

内置 Docker `HEALTHCHECK`，每 10 秒通过 `wget` 检查 `/healthz` 端点，启动等待 5 秒，超时 3 秒，最多重试 3 次。

### 7.2 资源控制

多层资源保护机制：

| 层级 | 机制 | 默认值 | 作用 |
|---|---|---|---|
| Echo 框架 | `BodyLimit` 中间件 | 10 MB | 拒绝超大请求体 |
| 认证层 | Service Token | (可选) | 阻止未授权访问 |
| 业务层 | `truncateUTF8` | 512 KB | 截断超长邮件正文 |

## 8. 依赖分析

| 依赖 | 版本 | 用途 |
|---|---|---|
| `labstack/echo/v4` | v4.15.1 | HTTP 框架，提供路由、中间件和上下文管理 |
| `golang.org/x/crypto` | v0.49.0 | Echo 的加密基础（间接） |
| `golang.org/x/net` | v0.52.0 | Echo 的网络基础（间接） |
| `golang.org/x/time` | v0.15.0 | Echo 的时间工具（间接） |

直接依赖仅 Echo 一个。所有邮件提供商的协议对接完全基于 Go 标准库实现：

- SMTP：`net/smtp` + `crypto/tls`
- MIME 构建：`encoding/base64` + `mime` + `strings`
- AWS SigV4：`crypto/hmac` + `crypto/sha256`
- REST API：`net/http` + `encoding/json`
- Sendmail：`os/exec`
- 随机 boundary：`crypto/rand`

不引入任何第三方邮件 SDK 或 AWS SDK，保持了代码的可控性和透明度。

## 9. 测试覆盖

项目包含四组测试文件：

| 测试文件 | 覆盖范围 |
|---|---|
| `config_test.go` | 默认配置值验证、单 SMTP 环境变量构建、JSON `MAILER_CONFIG` 解析 |
| `dispatch_test.go` | 未知类型错误、Test 适配器初始化、Send 发送、SendWith 指定 mailer、无 mailer 错误、MailerInfo 查询、优先级排序（high > mid > low）|
| `smtp_test.go` | MIME 纯文本、HTML multipart/alternative、附件 multipart/mixed、CC 头、Reply-To 头、自定义头注入、`formatAddr` 地址格式化 |
| `handlers_test.go` | 健康检查、发送成功、缺少 From/To/Subject 校验、Token 认证拒绝/Header 传递/QueryParam 传递、ListMailers 查询、`truncateUTF8` UTF-8 安全截断（含多字节字符边界测试）|

测试设计特点：

- **Test 适配器驱动**：所有 Dispatcher 和 HTTP 层测试使用 `test` 类型适配器，不依赖真实的邮件服务，测试可离线运行。
- **端到端验证**：`handlers_test.go` 使用 `httptest` 构建完整的 Echo 服务实例，从 HTTP 请求到 JSON 响应进行端到端验证。
- **MIME 格式验证**：`smtp_test.go` 验证生成的 MIME 格式包含正确的 Content-Type、boundary、头部和 base64 编码。
- **边界覆盖**：UTF-8 多字节字符截断（9 字节截断 3 字节中文字符的场景）、无 mailer 配置、未知 mailer 类型等边界场景均有覆盖。

## 10. 总结

gorge-mailer 是一个职责单一的邮件投递微服务，核心价值在于：

1. **统一适配器接口**：通过 `Adapter` 接口统一 7 种邮件提供商的发送行为，屏蔽了协议差异（SMTP、REST API、本地命令），新增提供商只需实现两个方法。
2. **优先级自动故障转移**：`Dispatcher` 按优先级排序所有适配器，发送失败自动尝试下一个，`PermanentError` 短路机制避免无意义的重试，兼顾了可靠性和效率。
3. **零第三方 SDK**：SES SigV4 签名、MIME 构建、各 REST API 调用全部手工实现，直接依赖仅 Echo 框架。消除了 AWS SDK 等重量级依赖，降低了部署复杂度和供应链风险。
4. **灵活的配置体系**：三重配置模式（文件、JSON 环境变量、单 mailer 环境变量）覆盖从开发到生产的所有场景，`MailerSpec` 的 `map[string]string` Options 设计使得配置层与适配器实现解耦。
5. **运维友好**：Docker 多阶段构建、健康检查端点、UTF-8 安全截断、结构化错误响应，开箱即用于容器化部署。
