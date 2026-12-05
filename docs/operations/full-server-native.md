---
last-reviewed: 2026-11-30
---
# Linux 原生一键建服

准备一台可联网的全新 Ubuntu 24.04 LTS 服务器（amd64 或 arm64），以及有 sudo 权限的账号。已有 FMO 服务器请参考[已有 FMO 接入教程](https://github.com/BI8SYN/rf-link-server-beacon/blob/main/docs/operations/coexist.md)。

## 1. 下载并安装

从[发行页](https://github.com/BI8SYN/rf-link-server-beacon/releases)下载同一版本的 `rf-link-server-native.zip` 和 `SHA256SUMS`。如果系统没有 `unzip`，先运行 `sudo apt update && sudo apt install unzip`。

```sh
grep '  rf-link-server-native\.zip$' SHA256SUMS | sha256sum -c - &&
  unzip rf-link-server-native.zip &&
  cd rf-link-server-native &&
  cp settings.example.json settings.json
```

编辑 `settings.json`，填写呼号、网格、服务器名称和负责人资料。`server.host` 填客户端能访问的域名或 IP。防火墙放行 `server.port` 对应的 TCP 端口，默认 1883。

```sh
sudo ./install.sh settings.json
```

安装器会自动安装、配置并启动 EMQX、SAS 和 Beacon。

## 2. 完成审批并验证

```sh
sudo /opt/rf-link-server/beacon native-stack status
```

看到 `pending_review` 后，请 Trust 管理员按申请编号 `enrollmentId` 到 [Trust 后台](https://trust.bi8syn.com/#enrollments)审核、签发并发布。Beacon 确认 MQTT 认证可用后开放连接并开始广播。看到 `broadcasting` 后，用客户端验证发现、登录和语音。

状态显示 `failed` 或审批后长时间无进展时，用 `sudo journalctl -u rf-link-native-beacon.service -n 80` 查看日志。安装失败或修改公告信息时，用同版安装包重跑。呼号和负责人资料沿用原申请。

## 可选操作

- **打开 EMQX Dashboard**。先在服务器上用 `sudo /opt/rf-link-server/beacon native-stack dashboard-password` 查看初始密码。再在自己的电脑上运行 `ssh -N -L 18083:127.0.0.1:18083 用户名@服务器地址`，用浏览器打开 `http://127.0.0.1:18083`，用户名为 `admin`。
- **备份或迁移**。先停止三项服务，再备份 `/etc/rf-link-server` 和 `/var/lib/rf-link-server`，保留文件属主和权限。
