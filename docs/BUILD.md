# 开发与构建

[返回使用说明](../README.md)

轻传使用 Go 标准库与 go-qrcode。浏览器资源通过 Go embed 随程序分发，不依赖在线 CDN。运行发布程序无需安装 Go、Node.js 或 Python。

## 从源码运行

使用 Go 1.23 或更新版本。1.1.0 发布时使用 Go 1.27.5。在仓库根目录执行以下命令。依赖已经存放在 `vendor/` 中。

```sh
go test -mod=vendor ./...
go vet -mod=vendor ./...
go run -mod=vendor . -local
```

去掉 `-local` 可在当前私有网络开启共享。需要竞态检测时，在支持的平台安装 C 工具链后运行 `go test -race ./...`。

| 参数 | 用途 |
| --- | --- |
| `-local` | 只监听本机回环地址，关闭附近发现 |
| `-name "会议室电脑"` | 指定显示名，默认取自电脑名 |
| `-hidden` | 启动时不在附近设备列表中发布本机，仍可通过连接码加入 |
| `-ip` | 指定本机已配置的私有 IPv4 地址，适合多网卡 |
| `-port` | 修改默认 TCP 8789 端口。需要附近发现时，请选 1024 至 65535 的未占用端口 |
| `-dir` | 指定支持硬链接的接收目录，请选择有写入权限的本地磁盘 |
| `-no-open` | 不自动启动浏览器。标准输出含发起人专用链接，切勿公开或写入共享日志 |

使用应用包中的可执行文件时，可在 Mac 终端运行 `/Applications/轻传.app/Contents/MacOS/QingChuan -hidden`。Windows 用户可在 PowerShell 的程序目录执行 `.\QingChuan-Windows-x64.exe -hidden`。修改参数前应先退出已有进程。

## 发布包

在装有 Xcode 命令行工具的 Mac 上执行 `./build.sh`，用 `OUT_DIR` 可指定另一个输出目录。脚本会编译两个平台、两套架构，合并 Mac 通用程序，使用临时签名并生成 ZIP、两份 Windows EXE、说明、许可文件与 SHA-256 清单。建议选择一个新的输出目录。

```sh
OUT_DIR="$PWD/dist/v1.1.0" ./build.sh
cd dist/v1.1.0
shasum -a 256 -c SHA256SUMS.txt
codesign --verify --strict 轻传.app
```

仅构建当前平台可运行 `go build -mod=vendor -trimpath -o QingChuan .`。Windows 的图标及版本资源已随仓库提供，更新资源时可用 go-winres v0.3.3 重新生成。

```sh
go-winres make --arch amd64,arm64 --in packaging/winres.json --file-version 1.1.0.0 --product-version 1.1.0.0
```

## 数据路径和验证

- TCP 服务绑定回环地址与所选的一个私有 IPv4 地址。局域网访问受同一子网约束。发现使用 UDP 组播 `239.255.87.89:48789`，间隔约 3 秒，超过约 13 秒未响应的设备会从列表移除。
- 访客上传时先在接收目录写入临时文件，再以硬链接提交最终文件名，避免覆盖同名文件。发起人分享文件时在系统临时目录留存副本。单文件下载支持 HTTP Range，上传尚不支持断点续传。ZIP 以 Store 模式流式写出。
- 运行内存测试需要 Mac、Python 3 和至少 512 MiB 以上的临时磁盘余量。在项目根目录执行下方命令。脚本仅监听本机，使用独立临时目录，前后计算 SHA-256，验证正常退出后的文件留存，随后清除测试目录。进程 RSS 由 `ps` 采样，可能漏掉瞬时峰值。

```sh
python3 scripts/measure_memory.py dist/v1.1.0/轻传.app/Contents/MacOS/QingChuan
```

1.1.0 在同一台 Mac 上验证过双浏览器收发、中文及同名文件、空文件、打包下载、换码和访问控制。两份程序分别绑定网线和 Wi-Fi 地址，验证过发现、申请、拒绝、允许和隐藏。已交叉编译 Windows x64 和 ARM64，尚未进行 Windows 真机或两台独立物理设备之间的互传测试。
