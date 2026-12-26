# gxu-drcom-cli

Dr.COM 校园网门户（广西大学 GXU-WLAN）的终端管理工具：登录、登出、切换账号、选择运营商、WLAN 开关、以及**定时/开机自动轮换账号并保持在线**。

> 非官方项目，仅用于个人学习与自用。请遵守学校网络使用规定。

## 功能

- `status`      —— WLAN 状态 + 账户信息（姓名、已用时长、已用流量、余额、上次登录/注销）+ 在线会话
- `login`       —— 登录（按账号配置自动带运营商后缀）
- `logout`      —— 登出（失败自动重试直到会话清除）
- `switch`      —— 切换账号（登出 → 登录目标账号）
- `wlan on|off|status` —— WLAN 无线电开关（WinRT Radio，按需 UAC 提权）
- `account add|list|rm` —— 账号管理（明文存 `%APPDATA%\drcom-cli\config.json`）
- `auto`        —— 自动轮换（详见下）
- `stress [n]`  —— 压测（反复 WLAN 重置 + 登出/登录切换）
- 无参数启动进入英文交互菜单

## 自动轮换 / 开机自启

- `3) Enable auto switch (start now)` / `drcom auto on`：开启自动轮换并立即启动守护进程（`Enabled=true`）
- `4) Disable auto switch (stop now)` / `drcom auto off`：关闭并停止（`Enabled=false`）
- `5) Install boot task` / `drcom auto install`：安装开机启动任务（BootTrigger，SYSTEM，**开机就运行，不需要登录**）
- `6) Uninstall boot task` / `drcom auto uninstall`：删除开机启动任务
- `drcom auto set <06:30> <23:30> <dayAccount> <nightAccount> [intervalSec] [wlanResetSec]`
- `drcom auto show` —— 查看当前配置与当前时段目标账号
- 个人热点（原 `8) Personal hotspot`）已并入 `7) Auto switch` 菜单（`7) -> 7) Personal hotspot`）及配置 `Auto.ForceHotspot`，随自动轮换一起启停：
  - 自动轮换运行期间（前台守护或开机任务守护）每轮保持个人热点 ON（即使无网络）
  - `drcom hotspot on|off|status` 单独查看/切换该开关
  - 关闭自动轮换（`4) Disable` / `drcom auto off`）或关闭 ForceHotspot 时，热点恢复系统正常控制（本工具强制打开的热点会被关闭）

守护进程每 `intervalSec`（默认 30s）检查一次：
- WLAN 无线电关闭 → 自动打开并连接 GXU-WLAN
- GXU-WLAN 可见但未连接 / 没有有效 10.x IP → WLAN off → 等待 → on → 重新扫描并连接
- 在线账号不是当前时段目标账号 / 外网不通 → 登出（重试）→ 登录目标账号
- 扫描不到 GXU-WLAN → 静默跳过

配置变更（`Enabled`）每轮重新读取，所以 `Disable` 对正在运行的守护进程也立即生效。

## 构建

需要 .NET SDK 10（Windows）：

```
dotnet build -c Release
bin\Release\net10.0-windows10.0.19041.0\drcom.exe
```

可把该 bin 目录加入用户 PATH，或在目录中创建 `drcom.cmd` 包装器。

## 配置

`%APPDATA%\drcom-cli\config.json`

```json
{
  "PortalIp": "172.17.0.2",
  "WlanProfile": "GXU-WLAN",
  "Accounts": [
    { "Name": "campus1", "Username": "学号", "Password": "密码", "Isp": "campus" },
    { "Name": "cmcc1",   "Username": "学号", "Password": "密码", "Isp": "cmcc" }
  ],
  "Auto": {
    "Enabled": false,
    "DayStart": "06:30", "DayEnd": "23:30",
    "DayAccount": "campus1", "NightAccount": "cmcc1",
    "IntervalSec": 30, "WlanResetSec": 3
  }
}
```

运营商 `Isp`：`campus`（校园网，无后缀）、`cmcc`（@cmcc）、`telecom`（@telecom）、`unicom`（@unicom）。

> 密码按要求以明文保存。请自行保管配置文件。

## 协议说明（门户行为摘要）

- 登录：`GET http://<portal>:801/eportal/portal/login?params=<AES>...`，AES-128-ECB-PKCS7，key `5c1d5ad4dea0e8dd`，`user_account = ",0," + 账号 + 后缀`
- 登出：`GET .../eportal/portal/logout?params=<AES>...`
- 状态：`http://<portal>/drcom/chkstatus`（GBK JSONP）；在线明细：`/eportal/portal/online_list`（UTF-8）
- 门户地址从 chkstatus 的 `ss6`/`v4serip` 自动解析，默认 `172.17.0.2`

## 已知限制

- 门户偶尔长时间无响应/超时（被限流或 AC 异常），守护进程会重试；高频连续登录/登出可能触发保护
- 注销后可能短暂残留会话（`is_perceive` / `is_radius_auth`），登录新账号可覆盖
- 仅支持 Dr.COM 门户 `login_method=1` 的学校
- 仅 Windows（WinRT Radio + schtasks）

## Linux 端（`linux/`）

同一仓库内的 Go 版客户端，与 Windows 端协议一致（同一套 AES-128-ECB 登录/注销、chkstatus、online_list）：

- 源码与说明见 [`linux/README.md`](linux/README.md)
- 功能：`status` / `online` / `login` / `logout` / `watch`（常驻保活）/ `accounts` / `check`
- 多账号轮换：`accounts` 数组 + `rotate_after_fails`，成功后回写 `active`
- 热点常驻：`hotspot.enabled` 守护 hostapd（Linux 上无法用 WinRT，改由 hostapd 承担热点）
- 交叉编译：`cd linux && make build-linux`（amd64 / arm64 静态二进制）

```sh
cd linux
make build-linux
sudo sh deploy/install.sh dist/drcom-linux-amd64
drcom -c /etc/drcom/config.json check
sudo systemctl enable --now drcom
```

## License

MIT
