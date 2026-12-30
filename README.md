# Auto-wxread
[![BuildWxread](https://github.com/ximplez/Auto-wxread/actions/workflows/build.yml/badge.svg)](https://github.com/ximplez/Auto-wxread/actions/workflows/build.yml)

自动化的微信阅读打卡工具

## 项目介绍 📚

本项目主要用于自动化的微信阅读打卡，通过模拟浏览器操作，实现自动登录、自动阅读等功能。
相比于其他的微信阅读打卡工具，采用浏览器模拟的方式能够更加准确地模拟用户的行为，避免因网络不稳定等因素导致的打卡失败等问题。

## 功能特性 🚀

- 支持自动登录微信阅读。
- 支持自动阅读指定的书籍。
- 支持自定义阅读时间，支持指定阅读时间和阅读页数。
- 支持自定义通知，包括飞书等。

---

## 使用方法 📝

**GitHub Actions 部署运行**

1. Fork 本项目。
2. **设置 Repository secrets**：仓库 Settings -> 左侧列表中的 Secrets and variables -> Actions，然后在右侧的 Repository secrets 中添加如下值
   - `NOTIFICATION_CONFIG_JSON`：飞书卡片通知配置 JSON。为空时关闭通知；程序会调用 feishu_bot_gateway 的 `/send_card` 接口
   - `PAT`：GitHub PAT Token（用于上传 Cookie 到 GitHub），需要具备 repo secret 写权限
3. **设置 Repository variables**：仓库 Settings -> 左侧列表中的 Secrets and variables -> Actions，然后在左侧的 Repository Variables 中添加如下值
   - `TARGET_TIME`：目标阅读时间（分钟）
   - `BOOK_NAME`：目标书名（可以为空，默认选择最近读的书）

飞书通知已切换为模板卡片通知。任务开始时会发送一张卡片，登录二维码、选书、阅读进度、异常、失败和完成总结都会通过 feishu_bot_gateway 的卡片更新能力更新到同一条消息中，减少刷屏并保留完整执行状态。

登录二维码会通过 gateway 的 `/send_card.images` 上传并嵌入卡片图片组件。卡片模板需要提前配置一个 `Image` 类型变量，默认变量名为 `content_image`；如果模板中使用其它变量名，可通过 `qrCodeImageVariable` 覆盖。wxread 仅在扫码阶段传递真实二维码图片，其它阶段不传图片参数；有图模板的占位图由 gateway 根据模板结构自动补齐。程序会在本地解码二维码。识别到微信读书登录确认链接时，卡片显示「打开登录确认页」按钮，二维码刷新时链接同步更新。若手机无法直接确认，可扫描卡片中的二维码。解码失败或地址不符合预期时，按钮仍打开二维码查看页。请勿转发登录卡片。图片上传时会从页面二维码 `src` 中提取 `base64,` 后的原始字符串写入 `images[].base64`，不会携带 `data:image/png;base64,` 前缀。

`NOTIFICATION_CONFIG_JSON` 示例：

```json
{
  "enabled": true,
  "gatewayBaseUrl": "https://your-worker.example.workers.dev",
  "gatewayAuthToken": "your-gateway-token",
  "appId": "cli_xxx",
  "templateId": "ctp_xxx",
  "templateVersionName": "1.0.0",
  "receiveIdType": "email",
  "receiveId": "name@example.com",
  "appName": "微信读书",
  "openId": "",
  "defaultUrl": "https://weread.qq.com/",
  "qrCodeImageVariable": "content_image",
  "progressNotifySeconds": 60
}
```


## 微信登录提醒（可选）

飞书继续更新卡片和二维码。微信首次取得有效链接时发送提醒，二维码过期后如仍未登录，会继续推送不同的新链接，在微信内点「👉 点击确认登录」即可打开确认页。链接过期后请扫飞书卡片中的最新二维码。微信失败或未启用不会改变登录和阅读结果。

1. 独立部署 [iLink 通知网关](https://github.com/ximplez/resource/tree/main/ilink_bot_gateway)。在 GitHub Actions 的 Secrets 中设置 `ILINK_GATEWAY_TOKEN`，它与网关的 `API_AUTH_TOKEN` 一致。不要填写腾讯机器人凭证。
2. 在 Actions 的 Variables 中设置 `ILINK_GATEWAY_URL` 为网关 HTTPS 基础地址，省略 `/send`。删除这个变量即可停用，工作流也会停止注入密钥。独立运行时直接使用同名环境变量。
3. 每次任务最多尝试发送 3 条微信提醒（含首次），同一链接只尝试一次。投递结果未知也计入上限。登录成功或腾讯明确拒收后停止补发。命令重试共享发送记录和拒收状态，手动重新运行会重新计数。网关受理不保证手机收到，微信长时间无交互后可能拒收。腾讯明确拒收时，飞书登录卡片会提示恢复步骤。先用卡片完成登录，再给微信机器人发一条消息并在[管理页](https://ilink-admin.ximplez.com/)刷新会话。

## 后续计划 📆

- [x] 支持登录后自动保存 Cookie
- [x] 支持自定义设备模拟
- [ ] 支持自定义浏览器代理
- [ ] 支持更多的通知方式

## 欢迎贡献 🤝
