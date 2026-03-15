# go-mailer

Phorge 独立邮件投递微服务，以 Go 实现，替代 PHP MetaMTA 适配层的邮件发送职责。

## 支持的邮件提供商

| 类型 | 说明 |
|------|------|
| `smtp` | 标准 SMTP 协议（含 TLS/SSL） |
| `sendmail` | 本地 sendmail 命令（默认 `/usr/sbin/sendmail`） |
| `ses` | Amazon SES (SendRawEmail API, SigV4) |
| `sendgrid` | SendGrid v3 API |
| `mailgun` | Mailgun v3 API |
| `postmark` | Postmark Email API |
| `test` | 测试适配器（内存存储，不实际发送） |

## 配置

### 环境变量

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `LISTEN_ADDR` | `:8110` | 监听地址 |
| `SERVICE_TOKEN` | (空) | API 鉴权 Token |
| `MAILER_CONFIG` | (空) | JSON 格式的 mailer 配置数组 |
| `MAILER_TYPE` | (空) | 单 mailer 模式的类型 |
| `MAX_RETRIES` | `250` | 最大重试次数 |
| `RETRY_WAIT` | `15` | 重试间隔（秒） |
| `BODY_LIMIT` | `524288` | 邮件体大小限制（字节） |

### JSON 配置格式 (MAILER_CONFIG)

```json
[
  {
    "key": "primary-smtp",
    "type": "smtp",
    "priority": 100,
    "options": {
      "host": "smtp.example.com",
      "port": "587",
      "user": "user@example.com",
      "password": "secret",
      "protocol": "tls"
    }
  },
  {
    "key": "fallback-sendgrid",
    "type": "sendgrid",
    "priority": 50,
    "options": {
      "api-key": "SG.xxxx"
    }
  }
]
```

### 各提供商选项

**SMTP**: `host`, `port`, `user`, `password`, `protocol` (tls/ssl/空)

**Sendmail**: `path` (默认 `/usr/sbin/sendmail`)

**SES**: `access-key`, `secret-key`, `region`, `endpoint`

**SendGrid**: `api-key`

**Mailgun**: `api-key`, `domain`, `api-hostname`

**Postmark**: `access-token`

## API

### 健康检查

```
GET /healthz
```

### 发送邮件

```
POST /api/mailer/send
X-Service-Token: <token>

{
  "message": {
    "from": {"name": "Phorge", "address": "noreply@example.com"},
    "to": [{"address": "user@example.com"}],
    "subject": "Hello",
    "textBody": "Hello, World!",
    "htmlBody": "<h1>Hello</h1>",
    "headers": [{"name": "X-Custom", "value": "value"}],
    "attachments": [{"filename": "a.txt", "mimeType": "text/plain", "data": "<base64>"}]
  },
  "mailerKeys": ["primary-smtp"]
}
```

### 查询配置的 Mailer

```
GET /api/mailer/mailers
X-Service-Token: <token>
```

## 构建 & 运行

```bash
go build -o github.com/soulteary/gorge-mailer ./cmd/server
MAILER_TYPE=smtp SMTP_HOST=localhost ./github.com/soulteary/gorge-mailer
```

## Docker

```bash
docker build -t github.com/soulteary/gorge-mailer .
docker run -p 8110:8110 -e MAILER_TYPE=smtp -e SMTP_HOST=mail.example.com github.com/soulteary/gorge-mailer
```

## 测试

```bash
go test ./...
```
