package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/ximplez/wxread/notify"
)

type loginFlow struct {
	wechat     *notify.ILinkClient
	tasks      sync.WaitGroup
	sendMu     sync.Mutex
	sent       []string
	awaitingQR bool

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

> 链接过期后请查看最新微信提醒或飞书二维码。`
}

const maxLoginNotifications = 3

// 在独立任务中串行发送，避免阻塞飞书和登录检测。先记录再提交，结果未知也不重发。
func (f *loginFlow) sendLoginLink(ctx context.Context, link string) {
	if link == "" || f.wechat == nil || ctx.Err() != nil {
		return
	}
	f.tasks.Go(func() {
		f.sendMu.Lock()
		defer f.sendMu.Unlock()
		if ctx.Err() != nil || f.rejected || len(f.sent) >= maxLoginNotifications {
			return
		}
		path, err := loginMarkerPath()
		if err != nil {
			log.Printf("微信限发记录不可用，跳过微信通知：%v", err)
			return
		}
		if path != "" {
			if _, err := os.Stat(path + ".rejected"); err == nil {
				f.markRejected(ctx)
				return
			} else if !errors.Is(err, os.ErrNotExist) {
				log.Printf("读取微信拒收标记失败，跳过微信通知：%v", err)
				return
			}
		}
		ok, err := f.claimLoginNotification(path, link)
		if err != nil {
			log.Printf("微信限发记录失败，跳过微信通知：%v", err)
			return
		}
		if !ok || ctx.Err() != nil {
			return
		}
		if err := f.wechat.Send(ctx, loginMessage(link)); err != nil {
			log.Printf("微信登录通知：%v", err)
			if errors.Is(err, notify.ErrILinkRejected) {
				if path != "" {
					if err := os.WriteFile(path+".rejected", nil, 0600); err != nil {
						log.Printf("保存微信拒收标记失败，命令重试可能再次推送：%v", err)
					}
				}
				f.markRejected(ctx)
			}
			return
		}
		log.Print("微信网关已受理登录通知")
	})
}

func (f *loginFlow) markRejected(ctx context.Context) {
	f.cardMu.Lock()
	defer f.cardMu.Unlock()
	f.rejected = true
	if ctx.Err() == nil {
		f.updateLoginCard()
	}
}

// 同一个 Actions job 的命令重试共享 RUNNER_TEMP，手动重新运行使用新 attempt。
func loginMarkerPath() (string, error) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return "", nil
	}
	dir, id, attempt := os.Getenv("RUNNER_TEMP"), os.Getenv("GITHUB_RUN_ID"), os.Getenv("GITHUB_RUN_ATTEMPT")
	if dir == "" || id == "" || attempt == "" {
		return "", errors.New("缺少 Actions 运行信息")
	}
	return filepath.Join(dir, "wxread-ilink-"+id+"-"+attempt), nil
}

// 每个名额以独占方式创建，仅保存摘要，避免登录链接落盘。
func (f *loginFlow) claimLoginNotification(path, link string) (bool, error) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(link)))
	if slices.Contains(f.sent, digest) {
		return false, nil
	}
	for len(f.sent) < maxLoginNotifications {
		if path == "" {
			f.sent = append(f.sent, digest)
			return true, nil
		}
		slot := fmt.Sprintf("%s.%d", path, len(f.sent))
		file, err := os.OpenFile(slot, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			data, err := os.ReadFile(slot)
			if err != nil {
				return false, err
			}
			if len(data) != len(digest) {
				return false, errors.New("限发记录不完整")
			}
			f.sent = append(f.sent, string(data))
			if string(data) == digest {
				return false, nil
			}
			continue
		}
		if err != nil {
			return false, err
		}
		_, err = file.WriteString(digest)
		if err = errors.Join(err, file.Close()); err != nil {
			return false, err
		}
		f.sent = append(f.sent, digest)
		return true, nil
	}
	return false, nil
}

func (f *loginFlow) updateLoginCard() {
	state := f.latest
	if f.rejected {
		state.Error = "微信拒收了登录通知。请先扫码登录，再给微信机器人发一条消息，前往[管理页](https://ilink-admin.ximplez.com/)刷新会话。"
	}
	notifyWxRead(notify.WxReadStatusLoginRequired, state)
}
