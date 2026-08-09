# Grok2API Custom

这是 `ambitionwula/grok2api-custom` 的定制版本，提供管理员端、普通用户端、用户钱包、Epay 充值、用户备注和密钥备注等功能。

## 主要功能

- 管理员和普通用户使用独立身份登录，并进入各自的功能界面。
- 普通用户可注册、退出登录、记住账号密码。
- 用户可查看余额、用量、充值记录，并通过 Epay 发起充值。
- 管理员可配置 Epay、充值比例和最低充值金额。
- 管理员可创建、编辑、停用用户，调整余额并添加私有备注。
- 用户备注和密钥备注仅管理员可见，不会通过普通用户接口返回。
- 保留 Grok Build、Grok Web、Grok Console、模型路由、媒体生成和请求审计能力。

## 一键部署（推荐）

适用于安装了 Git、Docker、Docker Compose v2 和 OpenSSL 的 Linux 服务器。

```bash
git clone https://github.com/ambitionwula/grok2api-custom.git
cd grok2api-custom
chmod +x scripts/deploy.sh
./scripts/deploy.sh
```

首次运行脚本时会自动完成以下操作：

1. 从 `config.example.yaml` 创建本地 `config.yaml`。
2. 随机生成 JWT 密钥和凭据加密密钥。
3. 随机生成 32 位初始管理员密码。
4. 拉取 GitHub Container Registry 镜像；镜像不可用时自动从源码构建。
5. 启动容器并等待健康检查通过。
6. 将初始管理员密码保存到仅当前服务器可读的 `.initial-admin-credentials`。
7. 启动成功后清空配置中的初始明文密码，避免长期保留。

部署完成后访问：

```text
http://服务器IP:8000
```

管理员用户名固定为 `admin`，密码以部署脚本最后显示的随机密码为准，也可以在服务器中查看：

```bash
cat .initial-admin-credentials
```

首次登录后请立即在界面中修改管理员密码，然后删除临时凭据文件：

```bash
rm .initial-admin-credentials
```

> 部署脚本只会在不存在 `config.yaml` 时生成密码。重复运行脚本不会修改已有管理员密码，也不会覆盖现有配置和数据。

## 自定义部署参数

默认端口为 `8000`，可在运行脚本时修改：

```bash
GROK2API_PORT=9000 ./scripts/deploy.sh
```

默认镜像为：

```text
ghcr.io/ambitionwula/grok2api-custom:latest
```

如需指定其他镜像：

```bash
GROK2API_IMAGE=你的镜像地址 ./scripts/deploy.sh
```

## Epay 充值配置

管理员登录后进入系统设置，填写以下内容：

- Epay 网关地址
- 商户 ID
- 商户密钥
- 本站公网回调地址
- 支付完成返回地址
- 充值比例
- 用户最低充值金额

支付宝可在用户钱包中正常发起支付。微信支付当前会提示“微信支付暂不可用，敬请期待”。

支付平台必须能从公网访问本站回调地址，否则订单可能一直显示为“待支付”。建议生产环境配置 HTTPS，并确认防火墙和反向代理允许回调请求。

## 普通用户使用

普通用户可以在登录页切换到用户入口：

1. 注册账号：用户名只能使用英文字母、数字或下划线，长度为 10～100 个字符。
2. 登录用户端：可查看自己的仪表盘、钱包、密钥、媒体和请求记录。
3. 钱包充值：输入充值额度并选择支付方式。
4. API 调用：使用用户自己的客户端密钥调用 `/v1/*` 接口。

管理员可以在用户管理中查看和编辑用户，用户备注仅管理员可见。

## 更新项目

### 管理员网页一键更新（推荐）

网页更新不是让应用容器直接操作 Docker。项目采用“网页提交请求 + 主机 systemd 更新器”的方式：更新器只会拉取本仓库的 `main` 分支，构建带提交号的独立镜像，启动后执行健康检查；如果检查失败，会自动恢复旧镜像。

首次部署完成后，在 Linux 服务器的项目源码目录安装一次主机更新器：

```bash
sudo chmod +x scripts/install-web-updater.sh scripts/web-update.sh
sudo ./scripts/install-web-updater.sh
```

安装脚本会自动识别当前容器使用的配置和数据挂载，备份原 Compose 文件，并将当前版本重新构建为托管镜像。安装完成后，管理员可进入“设置 → 关于与更新”，点击“立即更新”。

默认托管位置：

- 源码：运行安装脚本时所在的 Git 仓库
- 部署文件：`/opt/grok2api/compose.yaml`
- 更新状态：`/var/lib/grok2api-updater`
- 更新器配置：`/etc/grok2api-updater.conf`

如果源码位于其他目录，可明确指定：

```bash
sudo GROK2API_SOURCE_DIR=/opt/grok2api-source ./scripts/install-web-updater.sh
```

查看更新器状态和日志：

```bash
systemctl status grok2api-web-update.path
journalctl -u grok2api-web-update.service -n 100 --no-pager
```

### 命令行更新

未安装网页更新器时，也可以在服务器项目目录重复运行部署脚本：

```bash
git pull
./scripts/deploy.sh
```

脚本不会覆盖以下内容：

- `config.yaml`
- Docker 数据卷中的 SQLite 数据库
- 媒体文件
- 已有管理员密码

## 备份

生产环境至少应备份：

- `config.yaml`
- Docker 数据卷 `grok2api-custom_grok2api-data`
- Epay 和反向代理相关配置

`credentialEncryptionKey` 一旦用于保存账号凭据就不能随意更换，否则已有凭据将无法解密。

## 本地开发

后端：

```bash
cp config.example.yaml config.yaml
# 手动替换 config.yaml 中的三个安全占位值
make run
```

前端：

```bash
cd frontend
pnpm install
pnpm dev
```

生产构建与检查：

```bash
cd backend && go test ./...
cd ../frontend && pnpm lint && pnpm build
```

## 安全提示

- 不要上传 `config.yaml`、数据库、日志、账号导出、Cookie 或支付密钥。
- 公网部署建议使用 HTTPS，并在 `config.yaml` 中启用安全 Cookie。
- 首次登录后立即修改随机管理员密码并删除临时凭据文件。
- 定期备份配置、数据库和媒体文件。

## 开源说明

本项目基于原 Grok2API 项目进行定制，继续遵循仓库中的 MIT License。原项目版权声明保留在 [LICENSE](LICENSE) 中。
