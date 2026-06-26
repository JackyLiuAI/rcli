# rcli 使用教程

## 第一章：介绍

`rcli` 是一个基于 `ssh` 和 `rsync` 的命令行文件传输工具，用来在本机和远端服务器之间上传、下载文件。

它适合以下场景：

* 从服务器下载文件或目录到本机
* 把本机文件或目录上传到服务器
* 使用 SSH 公钥登录服务器
* 需要显示传输进度、速度和剩余时间

`rcli` 当前支持两个命令：

```bash
rcli get
rcli put
```

`get` 表示从远端下载到本机：

```bash
rcli get -r /remote/path -l ./local/path
```

`put` 表示从本机上传到远端：

```bash
rcli put -l ./local/path -r /remote/path
```

参数说明：

* `-r` 或 `--remote`：远端路径
* `-l` 或 `--local`：本地路径
* `--host`：指定服务器，可以写配置里的名字，也可以直接写 `user@host`

如果 `-l` 不填写，默认使用当前目录 `.`。

例如，下载远端文件到当前目录：

```bash
rcli get -r /srv/atlas/vault/ledger.sqlite
```

例如，上传本地文件到远端目录：

```bash
rcli put -l ./ledger.sqlite -r /srv/atlas/vault/
```

`rcli` 会自动判断远端路径是文件还是目录，并使用 `rsync` 显示传输进度。传输过程中看到类似下面的输出是正常的：

```text
131.07K 100% 1.40MB/s 0:00:00
```

## 第二章：配置步骤

### 1. 检查本机依赖

`rcli` 运行时依赖系统里的 `ssh` 和 `rsync`。如果需要从源码编译，还需要 `go`。

先确认它们可用：

```bash
ssh -V
rsync --version
go version
```

如果命令不存在，需要先安装。

Ubuntu / Debian：

```bash
sudo apt update
sudo apt install -y openssh-client rsync golang
```

CentOS / Rocky / AlmaLinux：

```bash
sudo yum install -y openssh-clients rsync golang
```

macOS：

```bash
brew install rsync go
```

### 2. 编译并安装 rcli

进入 `rcli` 源码目录后，把编译出来的程序放到用户自己的 `~/.local/bin` 目录：

```bash
mkdir -p ~/.local/bin
go build -o ~/.local/bin/rcli .
chmod +x ~/.local/bin/rcli
```

确认 `~/.local/bin` 已经在 `PATH` 里：

```bash
echo "$PATH"
```

如果输出里没有 `~/.local/bin`，把下面这一行加入当前 shell 的配置文件。

Bash 通常是 `~/.bashrc`：

```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc
source ~/.bashrc
```

Zsh 通常是 `~/.zshrc`：

```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc
source ~/.zshrc
```

确认安装成功：

```bash
which rcli
rcli
```

`which rcli` 应该输出类似：

```text
/home/your-user/.local/bin/rcli
```

直接运行 `rcli` 会显示用法说明，说明程序已经可以从任意目录执行。

### 3. 准备 SSH 公钥登录

`rcli` 使用 SSH 连接远端服务器。配置 `rcli` 之前，必须先保证本机可以直接用 `ssh` 登录远端。

先检查本机是否已有 SSH 公钥：

```bash
ls -l ~/.ssh/id_rsa.pub ~/.ssh/id_ed25519.pub
```

如果没有公钥，可以创建一个：

```bash
ssh-keygen -t ed25519 -C "rcli"
```

一路回车即可。生成后通常会得到：

```text
~/.ssh/id_ed25519
~/.ssh/id_ed25519.pub
```

把公钥复制到远端服务器。假设远端用户是 `xq7`，服务器地址是 `172.29.64.183`，SSH 端口是 `39418`：

```bash
ssh-copy-id -p 39418 xq7@172.29.64.183
```

如果服务器不支持 `ssh-copy-id`，可以手动复制公钥内容：

```bash
cat ~/.ssh/id_ed25519.pub
```

然后把输出内容追加到远端服务器的：

```text
~/.ssh/authorized_keys
```

### 4. 先建立一次 SSH 连接

第一次连接新服务器时，SSH 会要求确认服务器指纹。必须先手动连一次，让本机信任这台服务器：

```bash
ssh -p 39418 xq7@172.29.64.183
```

如果看到类似提示：

```text
Are you sure you want to continue connecting (yes/no/[fingerprint])?
```

输入：

```text
yes
```

然后确认能成功登录服务器。登录成功后可以退出：

```bash
exit
```


### 5. 创建 rcli 配置文件

`rcli` 会按顺序读取下面这些配置文件：

```text
./rcli.json
./.rcli.json
~/.rcli/config.json
```

推荐使用用户级配置文件：

```bash
mkdir -p ~/.rcli
nano ~/.rcli/config.json
```

写入以下内容：

```json
{
  "servers": [
    {
      "name": "nimbus",
      "host": "xq7@172.29.64.183",
      "port": 39418
    }
  ]
}
```

字段说明：

* `name`：服务器别名，之后可以用 `--host nimbus` 指定
* `host`：SSH 登录目标，格式是 `用户名@服务器地址`
* `port`：SSH 端口，不写时默认使用 `22`

如果配置文件里只有一台服务器，运行命令时可以省略 `--host`。

### 6. 测试 rcli 是否能连接

先用一个已存在的远端文件测试下载：

```bash
rcli get -r /srv/atlas/vault/ledger.sqlite
```

如果配置正确，会看到 `rsync` 的传输进度，并在当前目录得到文件：

```bash
ls -l ./ledger.sqlite
```

也可以显式指定服务器别名：

```bash
rcli get --host nimbus -r /srv/atlas/vault/ledger.sqlite
```

如果远端路径直接写成 `user@host:/path`，则不依赖配置文件中的默认服务器：

```bash
rcli get -r xq7@172.29.64.183:/srv/atlas/vault/ledger.sqlite
```

注意：这种写法当前不会自动带上配置文件里的 `port`，非 22 端口建议使用配置文件加 `--host`，或把服务器作为唯一配置项后省略 `--host`。

### 7. 下载文件和目录

下载远端文件到当前目录：

```bash
rcli get -r /srv/atlas/vault/ledger.sqlite
```

下载远端文件到指定目录：

```bash
rcli get -r /srv/atlas/vault/ledger.sqlite -l ./snapshot/
```

下载远端文件并指定本地文件名：

```bash
rcli get -r /srv/atlas/vault/ledger.sqlite -l ./ledger-backup.sqlite
```

下载远端目录：

```bash
rcli get -r /srv/atlas/vault -l ./snapshot/
```

### 8. 上传文件和目录

上传本地文件到远端目录：

```bash
rcli put -l ./ledger.sqlite -r /srv/atlas/vault/
```

上传本地文件并指定远端文件名：

```bash
rcli put -l ./ledger.sqlite -r /srv/atlas/vault/ledger-copy.sqlite
```

上传本地目录：

```bash
rcli put -l ./snapshot -r /srv/atlas/
```

### 9. 多台服务器配置

如果有多台服务器，可以这样配置：

```json
{
  "servers": [
    {
      "name": "nimbus",
      "host": "xq7@172.29.64.183",
      "port": 39418
    },
    {
      "name": "sable",
      "host": "m9k@192.168.73.41",
      "port": 48226
    }
  ]
}
```

多台服务器时必须用 `--host` 指定服务器：

```bash
rcli get --host nimbus -r /srv/atlas/vault/ledger.sqlite
rcli put --host sable -l ./release -r /opt/orbit/app/
```
