中文说明见 README.md（英文）或下方。# Bark macOS Client
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。简体中文 | [English](./README.md)
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。`BarkMac` 是自建 Bark 服务端的 macOS 菜单栏客户端：通过 SSE 接收推送、系统通知展示、声音播放与历史管理。

**v2.0 全量重写：** Go + Wails v3 + 内嵌 Web UI（keyrelay 式界面），原 Swift 实现已移除。构建见 `app/build.sh`。首次启动自动从旧版 `me.fin.bark.macos` UserDefaults 迁移配置与历史。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 功能简介
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。- 在 macOS 菜单栏中常驻运行
中文说明见 README.md（英文）或下方。- 连接自定义 Bark 服务端
中文说明见 README.md（英文）或下方。- 接收并展示推送通知
中文说明见 README.md（英文）或下方。- 支持首次注册设备并生成当前设备的接收标识
中文说明见 README.md（英文）或下方。- 适合作为自建 Bark 推送体系的桌面接收端
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 技术栈
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。- Swift
中文说明见 README.md（英文）或下方。- SwiftUI
中文说明见 README.md（英文）或下方。- macOS AppKit / UserNotifications 系统能力
中文说明见 README.md（英文）或下方。- Swift Package Manager
中文说明见 README.md（英文）或下方。- CryptoSwift
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 使用前说明
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。本客户端必须配合自建服务端使用。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。- 服务端仓库：[`https://github.com/htnanako/bark-server`](https://github.com/htnanako/bark-server)
中文说明见 README.md（英文）或下方。- 可用镜像：`htnanako/bark-server`
中文说明见 README.md（英文）或下方。- 可用镜像：`ghcr.io/htnanako/bark-server`
中文说明见 README.md（英文）或下方。- 没有公用服务端
中文说明见 README.md（英文）或下方。- 不可使用 Bark 官方服务器
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。如果你还没有部署服务端，请先完成服务端部署并确认访问地址可用，再继续安装客户端。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 安装
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。1. 从 Release 页面下载与你设备架构对应的 `.dmg` 安装包。
中文说明见 README.md（英文）或下方。2. 打开下载后的 `.dmg`。
中文说明见 README.md（英文）或下方。3. 将 `BarkMac.app` 拖动或移动到 `Applications` 文件夹。
中文说明见 README.md（英文）或下方。4. 前往 `Applications` 文件夹打开应用。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。如果系统提示安全确认，请按 macOS 的常规方式允许应用打开。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 首次配置
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。首次启动后，请先完成以下配置：
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。1. 填写你自己的 Bark 服务端 URL。
中文说明见 README.md（英文）或下方。2. 保存后先执行一次连接测试，确认服务地址可访问。
中文说明见 README.md（英文）或下方。3. 手动执行设备注册。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。设备注册完成后，应用会为当前设备生成对应的接收信息。后续你可以使用该设备的标识向这台 Mac 发送推送。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 推荐使用流程
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。1. 先部署并确认自建服务端可正常访问。
中文说明见 README.md（英文）或下方。2. 安装 macOS 客户端。
中文说明见 README.md（英文）或下方。3. 配置自定义服务器 URL。
中文说明见 README.md（英文）或下方。4. 执行测试连接。
中文说明见 README.md（英文）或下方。5. 手动注册当前设备。
中文说明见 README.md（英文）或下方。6. 使用注册后的设备信息进行推送测试。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 使用提示
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。- 如果你修改了服务端地址，建议重新测试连接并重新确认当前设备注册状态。
中文说明见 README.md（英文）或下方。- 如果长时间没有收到通知，请优先检查服务端是否正常运行，以及当前配置的服务器 URL 是否填写正确。
中文说明见 README.md（英文）或下方。- 建议只连接你自己部署和信任的服务端。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 关于官方 Bark
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。官方 Bark 是一个面向 iPhone 的推送通知应用，项目地址为 [`Finb/Bark`](https://github.com/Finb/Bark)，相关说明文档可参考 [`https://bark.day.app/`](https://bark.day.app/)。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。本项目是一个面向 macOS 的社区客户端，主要服务于自建 Bark 服务端的使用场景，用于在 Mac 上接收 Bark 推送。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。- 本项目不是官方 Bark 客户端
中文说明见 README.md（英文）或下方。- 本项目不提供官方 Bark 公共服务
中文说明见 README.md（英文）或下方。- 本项目不能直接替代官方 Bark iPhone 客户端
中文说明见 README.md（英文）或下方。- 本项目与官方 Bark 的定位不同，请分别参考各自的说明文档和发布内容
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。如果你已经在使用官方 Bark，可以把 `bark-macos` 理解为自建 Bark 体系下的 macOS 补充客户端。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 鸣谢
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。感谢官方 Bark 项目提供了优秀的产品思路、交互体验与使用文档，也为 Bark 推送生态建立了清晰的基础认知。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。感谢自建 Bark 服务端相关项目与维护工作，让 Bark 能够在私有化、自部署场景中持续使用与扩展。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。感谢所有参与部署、测试、反馈和改进建议的使用者。
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。## 获取更新
中文说明见 README.md（英文）或下方。
中文说明见 README.md（英文）或下方。后续版本请继续通过 Release 页面下载对应架构的最新 `.dmg` 安装包进行更新。
