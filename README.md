# ysu-go

> **BirD Dream! It's YsuGO!!!!!**

> 我也要被早八点名吗...

燕山大学（YSU）统一身份认证与教务系统的 Go SDK / CLI。


## 能做什么

- **统一认证 (`cas`)**：支持账密、验证码及短信 / 今日校园 / 微信扫码二次认证，尽量少打扰（也许吧）。
- **教务日常 (`jwxt` / `jwmobile`)**：看课表、查成绩与绩点、查考场、补考、学业完成度、学业预警、评教与课堂签到。
- **其他校园系统 (`xgxt` / `cxcypt` / `ldxt` / `xkjs`)**：学工综测、双创学分、劳动教育、竞赛搜索。

## 安装

```bash
# 直接下载预编译二进制（推荐）：前往 GitHub Releases 页面下载对应平台压缩包

# 作为 Go SDK 引入
go get github.com/Youwenqwq/ysu-go

# 安装 CLI
go install github.com/Youwenqwq/ysu-go/cmd/ysu@latest

# 或本地直接构建
go build -o ysu ./cmd/ysu
```

## 快速开始

```bash
# 交互式登录（支持终端无回显输密码 & 直接扫码）
./ysu login

# 查看今天还有没有早八
./ysu schedule --date 2026-04-01

# 看看这学期成绩和绩点
./ysu grades --term 2025-2026-1
./ysu gpa

# 需要喂给脚本时加上 --json（加 --raw 可查看原始字段）
./ysu schedule --json
```
