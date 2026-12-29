## 轻传 1.1.0 · 办公室局域网文件互传

**下载适合你的程序**，不需要安装开发环境。Mac 解压后打开「轻传.app」，Windows 双击 EXE 即可使用。

| 平台 | 下载 |
| --- | --- |
| Mac，Apple 芯片及 Intel | [Mac 通用版 ZIP](https://github.com/xuruochen1/qingchuan/releases/download/v1.1.0/QingChuan-macOS-universal.zip) |
| Windows，Intel 或 AMD 64 位 | [Windows x64 EXE](https://github.com/xuruochen1/qingchuan/releases/download/v1.1.0/QingChuan-Windows-x64.exe) |
| Windows，ARM 处理器 | [Windows ARM64 EXE](https://github.com/xuruochen1/qingchuan/releases/download/v1.1.0/QingChuan-Windows-ARM64.exe) |

[图文使用指南](https://github.com/xuruochen1/qingchuan/blob/v1.1.0/README.md) · [中文离线说明](https://github.com/xuruochen1/qingchuan/releases/download/v1.1.0/Quickstart-zh-CN.txt) · [SHA-256 校验](https://github.com/xuruochen1/qingchuan/releases/download/v1.1.0/SHA256SUMS.txt)

### 怎么传文件

1. 一台电脑运行轻传，其他人用浏览器打开邀请链接，或者填写地址和连接码。两台电脑都运行轻传时，可直接在「附近设备」申请加入，双方核对数字后允许连接。
2. 在同一个空间里拖入文件，或点击「选择文件」多选。收件人可以逐个下载或打包下载。发起电脑收到的文件已自动保存，点「接收文件夹」就能打开。
3. 完成后在发起电脑点「退出」并确认。升级前请先退出旧版。

### 大文件、内存与硬盘

- **不会同时下载到每一台电脑。** 访客上传 5 GB 文件，即使没人点下载，发起电脑也会在用户主目录的 `Downloads/轻传接收` 保存约 5 GB，退出后仍保留。其他人只看到记录，点击下载才保存副本。
- 发起人共享本机文件时，系统临时目录需要再容纳一份完整副本。正常退出清理临时副本，原件保留。请给接收盘、临时盘和下载盘预留空间。
- 一次 Apple 芯片 Mac 上的 512 MiB 单文件回环测试中，轻传主进程空闲驻留内存中位数 13.39 MiB，上传期间采样最高值 13.45 MiB。未计浏览器和系统缓存。并发量与环境会影响实际占用，这些数值不代表上限。

### 使用前请留意

- 仅适用于同一可互访的可信 IPv4 子网。Wi-Fi 和网线可以混用。若组播受限，请改用地址和连接码。
- 传输走未加密的 HTTP，所有空间成员可下载共享文件和直接上传。没有磁盘配额、逐文件确认或病毒扫描。请勿公开邀请链接或传输敏感资料。
- Mac 使用临时签名，未做 Apple 公证。Windows 未签名。请校验文件，遵守公司设备策略。已在同一台 Mac 上完成双实例测试，尚未在 Windows 真机或两台独立电脑之间验证。
- 轻传采用 [MIT 协议](https://github.com/xuruochen1/qingchuan/blob/v1.1.0/LICENSE)。分发时请保留版权与许可声明，并遵循[第三方许可](https://github.com/xuruochen1/qingchuan/blob/v1.1.0/THIRD-PARTY-NOTICES.txt)。
