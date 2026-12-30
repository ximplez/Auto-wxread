package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var ErrILinkRejected = errors.New("微信上游拒收")

type ILinkClient struct {
	client          http.Client
	endpoint, token string
}

// NewILinkClient 返回 nil 表示未启用微信通知。
func NewILinkClient(transport http.RoundTripper) *ILinkClient {
	base := strings.TrimSpace(os.Getenv("ILINK_GATEWAY_URL"))
	token := strings.TrimSpace(os.Getenv("ILINK_GATEWAY_TOKEN"))
	if base == "" && token == "" {
		return nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || token == "" {
		log.Print("微信网关配置不完整或地址无效，已跳过微信通知")
		return nil
	}
	// 禁止重定向携带登录链接或网关凭证。
	return &ILinkClient{
		endpoint: u.JoinPath("send").String(),
		token:    token,
		client: http.Client{
			Transport:     transport,
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *ILinkClient) Send(ctx context.Context, text string) error {
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("微信请求构造失败")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("微信请求超时或连接异常，投递结果未知")
	}
	defer resp.Body.Close()
	var result struct {
		Status       string
		UpstreamCode *int
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result); err != nil {
		return fmt.Errorf("微信网关响应异常 HTTP %d，投递结果未知", resp.StatusCode)
	}
	switch result.Status {
	case "accepted":
		if resp.StatusCode == http.StatusOK {
			return nil
		}
	case "rejected", "unavailable":
		if result.UpstreamCode != nil {
			return fmt.Errorf("%w HTTP %d，上游错误码 %d", ErrILinkRejected, resp.StatusCode, *result.UpstreamCode)
		}
		return fmt.Errorf("微信网关未受理 HTTP %d", resp.StatusCode)
	}
	return fmt.Errorf("微信投递结果未知 HTTP %d", resp.StatusCode)
}
