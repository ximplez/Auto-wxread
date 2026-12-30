package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ximplez/wxread/notify"
)

type loginFlow struct {
	wechat *notify.ILinkClient
	tasks  sync.WaitGroup

	// 微信响应可能晚于二维码刷新。串行更新同一张飞书卡片，始终保留最新二维码。
	cardMu   sync.Mutex
	latest   notify.WxReadCardState
	rejected bool
}

func loginMessage(link string) string {
	// 仅转义 Markdown 链接中的分隔字符，保留二维码原有的 URL 编码。
	target := strings.NewReplacer("(", "%28", ")", "%29", " ", "%20", "\\", "%5C").Replace(link)
	return `### 📚 微信读书

**登录状态已失效**

请在微信内完成登录确认。

[👉 点击确认登录](` + target + `)

---

> 如链接已失效，请使用飞书中的最新二维码。`
}

// 初次取码和后续刷新串行调用。微信只尝试首个有效链接，飞书始终更新。
func (f *loginFlow) sendLoginLink(ctx context.Context, link string) {
	if link == "" || f.wechat == nil || ctx.Err() != nil {
		return
	}
	client := f.wechat
	f.wechat = nil
	if !claimLoginNotification() {
		return
	}
	f.tasks.Go(func() {
		if err := client.Send(ctx, loginMessage(link)); err != nil {
			log.Printf("微信登录通知：%v", err)
			if errors.Is(err, notify.ErrILinkRejected) {
				f.cardMu.Lock()
				defer f.cardMu.Unlock()
				f.rejected = true
				if ctx.Err() == nil {
					f.updateLoginCard()
				}
			}
			return
		}
		log.Print("微信网关已受理登录通知")
	})
}

// 同一个 Actions job 的命令重试共享 RUNNER_TEMP，手动重新运行使用新 attempt。
func claimLoginNotification() bool {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return true
	}
	dir, id, attempt := os.Getenv("RUNNER_TEMP"), os.Getenv("GITHUB_RUN_ID"), os.Getenv("GITHUB_RUN_ATTEMPT")
	if dir == "" || id == "" || attempt == "" {
		log.Print("缺少 Actions 运行信息，跳过微信通知")
		return false
	}
	path := filepath.Join(dir, "wxread-ilink-"+id+"-"+attempt)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return false
	}
	if err != nil {
		log.Printf("微信限发标记创建失败，跳过微信通知：%v", err)
		return false
	}
	if err := file.Close(); err != nil {
		log.Printf("微信限发标记关闭失败：%v", err)
		return false
	}
	return true
}

func (f *loginFlow) updateLoginCard() {
	state := f.latest
	if f.rejected {
		state.Error = "微信拒收了登录通知。请先扫码登录，再给微信机器人发一条消息，前往[管理页](https://ilink-admin.ximplez.com/)刷新会话。"
	}
	notifyWxRead(notify.WxReadStatusLoginRequired, state)
}
