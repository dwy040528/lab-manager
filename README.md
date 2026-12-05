# 实验室综合管理系统

系统使用 Gin、SQLite、Vue 3 和 Element Plus。业务接口需要登录，账号角色分为负责人、代理、教师和普通成员。注册需要有效人员档案和一次性注册码。

## 使用可执行文件部署

将发行版中的可执行文件放到部署目录，在终端进入该目录。首次部署时可新建 `config.json`，内容如下。

```json
{
  "address": "127.0.0.1:8080",
  "database": "data/lab.db",
  "publicOrigin": "",
  "trustedProxies": []
}
```

### 启动命令行参数

| 参数 | 对应 JSON 字段 | 用途 |
| --- | --- | --- |
| `-config <路径>` | | 指定配置文件，默认为当前工作目录下的 `config.json`。 |
| `-address <地址:端口>` | `address` | 指定监听地址，例如 `127.0.0.1:8080`。 |
| `-database <路径>` | `database` | 指定 SQLite 文件。首次部署使用新的数据库路径。 |
| `-public-origin <来源>` | `publicOrigin` | 指定浏览器访问的完整来源，例如 `https://lab.example.org`，可省略。 |
| `-trusted-proxies <列表>` | `trustedProxies` | 指定可信代理的 IP 或 CIDR。JSON 使用数组，命令行使用逗号分隔，例如 `127.0.0.1,10.0.0.0/24`，可省略。 |
| `-init-admin` | | 初始化负责人，从终端读取密码，完成后退出。仅首次初始化时使用。 |
| `-admin-username <用户名>` | | 设置初始化时创建的负责人用户名，默认为 `admin`。 |
| `-h` | | 显示参数帮助并退出。 |

默认读取进程工作目录下的 `config.json`。使用 `-config <路径>` 可指定其他文件。相对数据库路径也以进程工作目录为准。仅提供部分服务参数时，服务使用配置文件中的参数。命令行同时提供非空的 `-address` 和 `-database` 时，会跳过配置文件，`-public-origin` 和 `-trusted-proxies` 可省略。

Windows PowerShell 使用配置文件初始化负责人，然后启动服务。

```powershell
.\lab-manager.exe -init-admin -admin-username admin
.\lab-manager.exe
```

Linux 对应命令如下。

```sh
./lab-manager -init-admin -admin-username admin
./lab-manager
```

如需完全使用命令行配置，初始化和日常启动时都应提供地址和数据库路径。两条命令应指向同一数据库。

```powershell
.\lab-manager.exe -address 127.0.0.1:8080 -database data/lab.db -init-admin -admin-username admin
.\lab-manager.exe -address 127.0.0.1:8080 -database data/lab.db
```

在 Linux 上，将上述命令的 `.\lab-manager.exe` 换成 `./lab-manager`。

初始化只需对新数据库运行一次。终端会提示输入密码，密码至少 6 个字符、最多 72 字节。初始化完成后，运行对应的日常启动命令。

## 从源码运行

需要 Go 1.26 或更新版本、Node.js 22、64 位 Windows 或 Linux。首次部署请为 `config.json` 配置一个新的数据库路径。以下命令从仓库根目录运行。

```powershell
Copy-Item config.example.json config.json
npm --prefix web ci
npm --prefix web run build
go run ./cmd/server -config config.json -init-admin -admin-username admin
go run ./cmd/server -config config.json
```

在 Linux 上，将第一行换成 `cp config.example.json config.json`。如果 64 位 Windows 上安装的是 32 位 Go，先在 PowerShell 中执行 `$env:GOARCH = 'amd64'`。

初始化命令只需对新数据库运行一次。命令在终端读取密码，要求至少 6 个字符、最多 72 字节。之后每次启动只需运行最后一条命令。默认数据库位于进程工作目录的 `data/lab.db`。

## 从源码编译并打包

安装 Go 1.26 或更新版本和 Node.js 22 后，从仓库根目录执行对应平台的命令。先构建前端，Go 编译时会将前端产物嵌入可执行文件。发行包包含可执行文件和配置模板。

### Windows x64（PowerShell）

```powershell
npm --prefix web ci
npm --prefix web run build
New-Item -ItemType Directory -Force -Path release | Out-Null
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -trimpath -o release/lab-manager.exe ./cmd/server
Copy-Item config.example.json release/config.example.json -Force
Compress-Archive -Path release/lab-manager.exe,release/config.example.json -DestinationPath release/lab-manager-windows-amd64.zip -Force
```

### Linux x64

```sh
npm --prefix web ci
npm --prefix web run build
mkdir -p release
GOOS=linux GOARCH=amd64 go build -trimpath -o release/lab-manager ./cmd/server
cp config.example.json release/config.example.json
tar -czf release/lab-manager-linux-amd64.tar.gz -C release lab-manager config.example.json
```

将对应平台的压缩包解压到部署目录，按 [使用可执行文件部署](#使用可执行文件部署) 完成初始化和启动。

## 操作指南

1. 服务启动后，在浏览器打开 `http://127.0.0.1:8080`，使用初始化时创建的负责人账号登录。
2. 在「成员管理」或「指导老师管理」中点击新增，填写人员姓名和对应的学号或工号。批量录入可使用对应模块的 Excel 导入功能。
3. 负责人在「系统管理 → 注册码」为指定人员生成注册码。代理可通过页面顶部的「注册码」为成员生成。请将注册码交给对应人员，注册码有效期为 24 小时，生成时仅显示一次。
4. 成员或教师在登录页点击「注册」，选择身份，填写与档案一致的姓名和学号或工号，再填写注册码、用户名和密码。注册成功后返回登录页登录。
5. 从侧栏进入对应业务模块，可搜索记录并打开「详情」。拥有管理权限的账号可在列表新增或编辑记录。成员的关联项目、计划参加竞赛和发展方向可在成员详情中查看。

### Excel 导入与导出

在相应模块点击「下载模板」，填写后点击「导入」并选择 `.xlsx` 文件。按需选择「仅新增」或「新增或更新」，再点击「预校验」。根据提示的行号和字段修改文件，重新上传并通过预校验后，点击「确认导入」写入数据。仅新增会忽略表内 ID，由系统在导入时分配新 ID。新增或更新时，填写的 ID 必须属于当前系统。需要导出数据时，在对应模块点击「导出」。

Excel 导出支持当前筛选结果和跨页勾选的记录。可在成员列表勾选成员后导出其发展方向。成员名单支持选择字段，并可附带「关联项目」和「实际参赛记录」工作表，附表通过成员名单行号对应主表。教师可导出资产名单和成员名单，成员字段及关联记录遵循教师现有查看权限。

### 数据字典

负责人可在「系统管理 → 数据字典」选择类型并维护字典项。成员发展目标和项目性质支持新增、编辑、停用、重新启用和删除。业务记录保存字典值，修改显示名称会更新界面展示。已被业务引用的字典值锁定，相关字典项可停用，原有引用可保留或移除。系统内置枚举只开放显示名称、排序权重和备注。维护记录可在「操作日志」查看。

Excel 模板的「字典选项」工作表列出当前启用的字典值与显示名称。导入和导出使用字典值。更新原记录时可保留该记录已有的停用值。

升级前请保留一份数据库备份。新版首次启动时自动创建字典类型和字典项表，并迁移旧设置中的有效显示名称和排序权重。历史业务数据沿用原来的字典值，额外发现的动态字典值以停用状态注册。新版支持恢复第 1 版业务备份，恢复时自动执行同样的迁移。

## 公网部署

使用 HTTPS 反向代理，设置 `publicOrigin` 为用户浏览器访问的完整来源，例如 `https://lab.example.org`。后端启用安全 Cookie，并校验请求来源及 CSRF 令牌。后端保持绑定本机或内网，防止绕过代理直接访问。仅在代理正确覆盖客户端 IP 请求头时，将代理 IP 或 CIDR 写入 `trustedProxies`。

数据库、备份和日志保存在公开静态目录之外，限制系统账户读取权限。按运维需要执行 SQLite 一致性备份。登录和注册有频率限制，多代理部署前应确认请求真实来源能被正确识别。

## 账号管理

系统根据注册身份自动分配角色。

负责人可管理账号状态、重置密码、提升或撤销代理和强制注销。重置后产生的临时密码仅显示一次，用户登录后须修改密码。首次移交前，未绑定档案的负责人须在系统管理中绑定本人有效成员档案。移交时验证密码并二次确认，双方原会话失效。

成员发展方向与系统角色相互独立。角色、档案和业务范围决定列表、详情、Excel 导入导出的访问权限。

普通成员可在成员管理中查看其他成员的学号、姓名、专业、职责和档案状态。发展目标、技术方向和技能在普通成员视角下仅本人可查看。项目、实际参赛记录和发展方向按各自的访问权限展示。

普通成员可新增项目和参赛记录。新增项目由本人担任负责人，新增参赛记录须包含本人。表单自动带入本人，其他成员和指导老师可以按实际情况选择。普通成员创建的记录由具备管理权限的账号编辑或删除。

普通成员可在「成员发展方向」新增和编辑本人的记录，负责人可为成员新增记录。每人一份发展方向，关联项目、计划参赛竞赛和备注均可留空。

普通成员可查看指导老师的工号、学院、职称、邮箱、手机号和指导方向。教师可新增成员和资产，普通成员可新增资产。成员档案和资产的编辑、删除由具备相应管理权限的账号执行。

竞赛库默认先展示重点关注的竞赛，同组按 ID 升序排列。

## 备份恢复

负责人在「系统管理 → 备份恢复」点击「下载备份」保存业务数据。恢复时，选择备份的 `.db` 文件，点击「恢复」并输入负责人密码。恢复会覆盖当前业务数据，系统会核对当前账号关联的成员和教师档案。恢复成功后，所有会话和未使用的注册码都会失效。

业务备份包含业务档案、数据字典和设置，排除账号、会话、注册码和审计记录。完整灾难恢复可使用 SQLite 的 `.backup` 命令，完整备份包含账号和审计数据，应妥善保管。

## 验证

先运行 `npm --prefix web run build` 更新嵌入的前端，再运行 `go test ./...`。Windows 32 位 Go 环境可设置 `GOARCH=amd64`。
