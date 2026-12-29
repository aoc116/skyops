# 综合管理平台 - 原生 RDP / Guacamole 中转部署

## 1. 架构

本方案使用：

- Go 远程桌面网关
- Apache Guacamole guacd
- FreeRDP RDP 客户端插件
- stunnel TLS 中转
- systemd 服务管理
- Nginx WebSocket 反向代理

所有组件运行在宿主机。

不需要容器运行时。

架构：

```
Browser
   |
   | HTTPS / WSS
   v
Nginx
   |
   | WebSocket
   v
Go Management Backend
   |
   | guacd TLS
   v
Regional Relay
   |
   | Loopback
   v
guacd
   |
   | RDP
   v
Windows Server
```

## 2. 主控节点部署

主控节点安装：

- Go 管理服务
- PostgreSQL
- Nginx
- guacd
- RDP Provider

Ubuntu / Debian：

```bash
chmod +x install-guacd.sh
sudo ./install-guacd.sh --mode local
```

RHEL 系：

```bash
sudo ./install-guacd.sh --mode local
```

本地 guacd：

```
127.0.0.1:4822
```

禁止从公网直接访问 4822。

## 3. 海外中转节点部署

每个地域独立部署一台 Linux 中转服务器。

例如：

- 美国洛杉矶
- 美国纽约
- 德国法兰克福
- 日本东京
- 新加坡
- 中国香港

节点安装 guacd 和 TLS 入口：

```bash
sudo ./install-guacd.sh \
  --mode relay \
  --guacd-port 4822 \
  --listen-address 0.0.0.0 \
  --listen-port 4823 \
  --tls-cert /etc/ssl/relay/fullchain.pem \
  --tls-key /etc/ssl/relay/privkey.pem
```

本机结构：

```
127.0.0.1:4822
    |
    | stunnel
    v
0.0.0.0:4823 TLS
```

安装脚本会把证书和私钥复制到专用目录：

```
/etc/stunnel/certs/relay-fullchain.pem
/etc/stunnel/certs/relay-privkey.pem
```

目录权限为 `0750`，私钥权限为 `0640`，属主为 `root:guacd`。stunnel 只读取这份副本，不直接依赖 `/etc/letsencrypt/live` 等可能禁止 `guacd` 用户遍历的目录。

## 4. TLS 证书

中转节点必须使用可信 TLS 证书。

证书必须包含：

```
Subject Alternative Name
```

例如：

```
relay-us.example.com
```

证书与私钥必须匹配。

检查：

```bash
openssl x509 \
  -in /etc/ssl/relay/fullchain.pem \
  -noout -subject -issuer -dates
```

检查私钥：

```bash
openssl pkey \
  -in /etc/ssl/relay/privkey.pem \
  -noout
```

比较证书和私钥公钥：

```bash
openssl x509 \
  -in /etc/ssl/relay/fullchain.pem \
  -pubkey -noout |
  openssl pkey -pubin -outform DER |
  sha256sum

openssl pkey \
  -in /etc/ssl/relay/privkey.pem \
  -pubout -outform DER |
  sha256sum
```

两次 SHA256 必须一致。

证书续期后，必须重新复制证书并重启 TLS 服务。建议配置 ACME deploy hook：

```bash
chmod +x deploy/native/acme-deploy-hook.sh

certbot renew --deploy-hook \
  /opt/xiagaoxiagmu/deploy/native/acme-deploy-hook.sh
```

如果证书不在 certbot 的 `RENEWED_LINEAGE` 目录，可显式传入：

```bash
RELAY_TLS_CERT=/etc/ssl/relay/fullchain.pem \
RELAY_TLS_KEY=/etc/ssl/relay/privkey.pem \
  deploy/native/acme-deploy-hook.sh
```

该钩子会把新证书复制到 `/etc/stunnel/certs/`，并在 `guacd-relay-tls.service` 已启用时重启该服务。

## 5. 服务检查

guacd：

```bash
systemctl status guacd
```

TLS：

```bash
systemctl status guacd-relay-tls
```

日志：

```bash
journalctl -u guacd -f
journalctl -u guacd-relay-tls -f
```

监听：

```bash
ss -lntp | grep -E '4822|4823'
```

预期：

```
127.0.0.1:4822
0.0.0.0:4823
```

## 6. TLS 连通性测试

从主控执行：

```bash
openssl s_client \
  -connect relay-us.example.com:4823 \
  -servername relay-us.example.com \
  -verify_return_error \
  -showcerts
```

必须满足：

```
Verify return code: 0 (ok)
```

禁止在生产环境跳过证书验证。

## 7. 数据库中登记中转节点

协议模式：

```
guacd_tls
```

地址：

```
relay-us.example.com
```

端口：

```
4823
```

TLS ServerName：

```
relay-us.example.com
```

状态：

```
启用
```

健康检查：

```
POST /api/v1/relays/:id/probe
```

只有健康节点才允许参与自动选优。

## 8. 本地节点登记

本地节点：

```
address = 127.0.0.1
port = 4822
protocol_mode = guacd_local
```

IPv6：

```
address = ::1
```

本地模式禁止使用非 Loopback 地址。

## 9. 网络防火墙

主控：

- 443/TCP：Web 控制台
- 8080/TCP：仅本机 Go 服务
- 4822/TCP：仅本机 guacd

海外中转：

- 4823/TCP：TLS guacd 中转入口
- 4822/TCP：仅本机
- Windows RDP 目标端口：只允许必要的来源网络访问

不要将 4822 直接开放到公网。

Windows 服务器应限制 RDP 3389 的来源地址。

如果中转节点固定，优先只允许中转节点出口 IP 访问 Windows 3389。

## 10. 自动选优

系统按照：

1. 节点启用状态
2. 健康状态
3. 当前并发容量
4. RTT
5. 优先级
6. 权重

选择最佳中转节点。

探测周期应由主控调度任务管理。

用户也可以手动选择中转节点。

前端展示的延迟是中转节点探活 RTT，不是 Windows 桌面实时往返延迟。

## 11. 连接安全

- 浏览器只连接 Go WebSocket。
- 浏览器不连接 guacd。
- 一次性票据只允许消费一次。
- RDP 密码不进入票据。
- RDP 密码不写入日志。
- TLS 必须验证证书。
- 本地明文仅允许 Loopback。
- 节点停用后不能继续建立新会话。
- 已经建立的会话应在断连时释放连接计数。

## 12. 常用运维命令

重启 guacd：

```bash
systemctl restart guacd
```

重启 TLS：

```bash
systemctl restart guacd-relay-tls
```

查看 guacd 日志：

```bash
journalctl -u guacd --since "10 minutes ago"
```

查看 TLS 日志：

```bash
journalctl -u guacd-relay-tls --since "10 minutes ago"
```

查看服务启动失败：

```bash
systemctl --failed
```

查看端口：

```bash
ss -lntp
```

## 13. 升级建议

升级前备份：

- /etc/xiagaoxiagmu/guacd
- /etc/stunnel/certs
- TLS 证书
- systemd 服务文件
- 中转节点数据库记录

升级后：

1. 检查 guacd 版本。
2. 检查 RDP 插件。
3. 检查 Loopback 监听。
4. 检查 TLS 证书。
5. 执行 TLS 连通性测试。
6. 执行一次真实 Windows RDP 登录。
7. 检查中转连接计数是否正确释放。

## 14. 故障诊断

### guacd 无法启动

```bash
journalctl -u guacd -n 100 --no-pager
```

### RDP 插件加载失败

```bash
find /usr/lib /usr/lib64 /usr/local/lib \
  -name 'libguac-client-rdp.so'
```

### TLS 连接失败

```bash
openssl s_client \
  -connect relay-us.example.com:4823 \
  -servername relay-us.example.com
```

### 证书验证失败

检查：

- 证书是否过期
- ServerName 是否匹配
- 中转节点 CA 是否受信任
- 完整证书链是否正确

### Windows 无法连接

检查：

- Windows RDP 是否开启
- 3389 是否监听
- 防火墙来源 IP
- Windows 账号权限
- NLA 配置
- RDP 目标地址是否可由中转节点访问
