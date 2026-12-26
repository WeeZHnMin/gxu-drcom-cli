# drcom-linux（gxu-drcom-cli 的 Linux 端）

广西大学 Dr.COM eportal 网页认证的 Linux 命令行客户端，与 Windows 端 `scripts/drcom.mjs` 行为对齐。

## 目录

```
drcom-linux/
├── cmd/drcom/          主程序（status / online / login / logout / watch / check / accounts / init-config）
├── internal/portal/    AES-128-ECB、login、logout、chkstatus、online_list
├── internal/netinfo/   动态取本机网卡 IP/MAC
├── internal/config/    JSON 配置 + 多账号轮换 + 热点配置
├── internal/accounts/  账号结构
├── internal/hotspot/   hostapd 热点守护（常驻打开）
├── deploy/             systemd unit + install.sh
└── dist/               已编译的 Linux 二进制
```

## 已编译产物（可直接拷到 Linux 用）

| 文件 | 架构 | 说明 |
|---|---|---|
| `dist/drcom-linux-amd64`（构建产物，不入库） | x86_64 | 普通 PC/服务器 |
| `dist/drcom-linux-arm64` | aarch64 | ARM 服务器/部分路由器/开发板 |

静态链接，无任何运行时依赖，文件放上去 `chmod +x` 即可用。

## 在 Linux 上快速开始

```sh
# 1. 安装到 /usr/local/bin，生成 /etc/drcom/config.json
sudo sh deploy/install.sh dist/drcom-linux-amd64

# 2. 编辑配置：username / password / isp_suffix（如 @cmcc），必要时改 portal_host / interface
sudo nano /etc/drcom/config.json
sudo chmod 600 /etc/drcom/config.json

# 3. 离线自检（看网卡、IP、MAC 是否正确，不发请求）
drcom -c /etc/drcom/config.json check

# 4. 手动测试
drcom -c /etc/drcom/config.json status
drcom -c /etc/drcom/config.json login
drcom -c /etc/drcom/config.json logout

# 5. 启用常驻保活（未在线自动登录、定时检查、失败退避重连）
sudo systemctl enable --now drcom
journalctl -u drcom -f
```

也可以不用 systemd，直接 `sudo drcom -c /etc/drcom/config.json watch`。

## 配置说明（config.json）

| 字段 | 默认 | 说明 |
|---|---|---|
| `portal_host` | `172.17.0.2` | portal 地址（IP 或域名） |
| `portal_scheme` | `http` | `http` / `https` |
| `chk_port` | `80` | chkstatus 端口 |
| `eportal_port` | `801` | eportal 端口 |
| `interface` | `auto` | 网卡名；`auto` 自动选带默认路由的网卡 |
| `ip` / `mac` | 空 | 留空自动取网卡；手动填时 `mac` 为 12 位无分隔符 |
| `username` | — | 学号/账号 |
| `password` | — | 密码 |
| `isp_suffix` | 空 | `@cmcc` / `@unicom` / `@telecom` 等 |
| `account_prefix` | `,0,` | 与页面 `account_prefix` 一致 |
| `rcn` | `ZZVMPfZk` | 与 `loadConfig.json` 一致 |
| `js_version` | `4.2.1` | 页面版本 |
| `login_method` | `1` | 1=portal 加密模式 |
| `terminal_type` | `1` | 1=PC |
| `check_interval_sec` | `30` | watch 检查间隔 |
| `http_timeout_sec` | `10` | 单次 HTTP 超时 |
| `reconnect_backoff_sec` / `max_backoff_sec` | `10` / `300` | 失败退避 |
| `accounts` | 无 | 多账号数组 `[{"username","password","isp_suffix","disabled"}]`；非空时忽略顶层 username/password |
| `active` | `0` | 当前账号索引（轮换后可持久化） |
| `accounts_persist` | `false` | 轮换后是否把 active 写回 config.json |
| `rotate_after_fails` | `3` | 当前账号连续失败几次后切下一个 |
| `hotspot.enabled` | `false` | 是否守护 hostapd 热点常驻 |
| `hotspot.interface` | — | 热点网卡（必须与上网 `interface` 不同） |
| `hotspot.hostapd_conf` | `/etc/hostapd/hostapd.conf` | hostapd 配置 |
| `hotspot.hostapd_bin` | `hostapd` | 可执行文件 |
| `hotspot.check_interval_sec` | `5` | 守护检查间隔 |

### 多账号轮换

`watch` 下当前账号登录连续失败（返回非 1 / 预配置的 msg，或登录成功但复核不在线）达到 `rotate_after_fails` 次，
自动切换到下一个未 `disabled` 的账号；网络层异常（超时/连不上 portal）不计入失败、不会换号。
`accounts_persist=true` 时把新的 `active` 原子写回配置文件（权限保持 0600）。
可用 `drcom -c config.json accounts` 查看列表（`*` 为当前）。

### 热点常驻（hostapd）

`hotspot.enabled=true` 时 `watch` 会并行守护 hostapd：进程不在就拉起，异常退出 5 秒内重启；
若 `pgrep -x hostapd` 发现已有系统（systemd）管理的 hostapd，则不重复启动。
启用时 `interface` 不能为 `auto`，且必须与 `hotspot.interface` 不同网卡；退出时会给自启的 hostapd 发 SIGTERM。

hostapd 配置示例（`/etc/hostapd/hostapd.conf`，Ubuntu）：

```ini
interface=wlan1
driver=nl80211
ssid=drcom-ap
hw_mode=g
channel=6
wpa=2
wpa_passphrase=你的密码
wpa_key_mgmt=WPA-PSK
country_code=CN
```

## 与 Windows 端一致性

- `internal/portal/portal_test.go` 用 `scripts/golden.txt` 中 Node `crypto`（AES-128-ECB）生成的黄金向量做测试，保证登录/注销密文与 `scripts/drcom.mjs` 逐字节一致。
- 接口、参数、字段顺序、随机数范围（500–10499）、callback（`dr1001`）、`jsVersion` 均对齐 `scripts/drcom.mjs` 与 `page.js`。

## 从源码构建

```sh
# 需要 Go 1.22+；Go 内置交叉编译
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/drcom-linux-amd64 ./cmd/drcom
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/drcom-linux-arm64 ./cmd/drcom
go test ./...
```

## 说明

- 账号密码保存在配置文件（`chmod 600`），`-v` 模式会打印载荷，注意不要把日志外传。
- 仅用于本人账号在合规使用校园网的前提下自动登录。
