package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/ximplez/wxread/device_cfg"
	"github.com/ximplez/wxread/notify"
)

type recordNotifier struct {
	upserts  []notify.CardMessage
	progress []notify.CardMessage
}

func (r *recordNotifier) Upsert(message notify.CardMessage) {
	r.upserts = append(r.upserts, message)
}

func (r *recordNotifier) NotifyProgress(message notify.CardMessage) {
	r.progress = append(r.progress, message)
}

func resetWxReadTestState(t *testing.T) *recordNotifier {
	t.Helper()

	oldBookTitle := bookTitle
	oldTargetReadTime := targetReadTime
	oldCookies := cookies
	oldDebug := debug
	oldDeviceCfg := deviceCfg
	oldFinishedBook := finishedBook
	oldTotalReadTime := totalReadTime
	oldTotalReadPageCnt := totalReadPageCnt
	oldCurCatalog := curCatalog
	oldNotifier := notifier
	oldAccessWebWithCtx := accessWebWithCtx
	oldCheckLogin := checkLogin
	oldDoLoginAction := doLoginAction

	recorder := &recordNotifier{}
	bookTitle = "book"
	targetReadTime = time.Minute
	cookies = ""
	debug = false
	deviceCfg = device_cfg.IPadPro
	finishedBook = false
	totalReadTime = 0
	totalReadPageCnt = 0
	curCatalog = nil
	notifier = recorder
	accessWebWithCtx = func(context.Context, chromedp.Tasks, bool) error {
		return nil
	}
	checkLogin = func(context.Context) (bool, error) {
		return true, nil
	}
	doLoginAction = func() chromedp.ActionFunc {
		return func(context.Context) error {
			return nil
		}
	}

	t.Cleanup(func() {
		bookTitle = oldBookTitle
		targetReadTime = oldTargetReadTime
		cookies = oldCookies
		debug = oldDebug
		deviceCfg = oldDeviceCfg
		finishedBook = oldFinishedBook
		totalReadTime = oldTotalReadTime
		totalReadPageCnt = oldTotalReadPageCnt
		curCatalog = oldCurCatalog
		notifier = oldNotifier
		accessWebWithCtx = oldAccessWebWithCtx
		checkLogin = oldCheckLogin
		doLoginAction = oldDoLoginAction
	})

	return recorder
}

func TestNotifyWxReadWrappersBuildCards(t *testing.T) {
	recorder := resetWxReadTestState(t)

	notifyWxRead(notify.WxReadStatusStarting, wxReadState(0, "", "starting"))
	notifyWxReadProgress(wxReadState(30*time.Second, "", "reading"))

	assertStatuses(t, recorder.upserts, []string{string(notify.WxReadStatusStarting)})
	assertStatuses(t, recorder.progress, []string{string(notify.WxReadStatusReading)})
}

func TestAccessWebChromeStartFailureUpdatesLoadingAndFailedOnly(t *testing.T) {
	recorder := resetWxReadTestState(t)
	accessWebWithCtx = func(context.Context, chromedp.Tasks, bool) error {
		return errors.New("chrome failed to start:\nexit status 1")
	}

	err := accessWeb()

	if err == nil || !strings.Contains(err.Error(), "chrome failed to start") {
		t.Fatalf("accessWeb() err = %v, want chrome failed to start", err)
	}
	assertStatuses(t, recorder.upserts, []string{
		string(notify.WxReadStatusLoading),
		string(notify.WxReadStatusFailed),
	})
	assertStatuses(t, recorder.progress, nil)
}

func TestAccessWebInProgressFailureUpdatesWarningThenFailed(t *testing.T) {
	recorder := resetWxReadTestState(t)
	totalReadPageCnt = 3
	accessWebWithCtx = func(context.Context, chromedp.Tasks, bool) error {
		return errors.New("page action failed")
	}

	err := accessWeb()

	if err == nil {
		t.Fatal("accessWeb() err = nil, want error")
	}
	assertStatuses(t, recorder.upserts, []string{
		string(notify.WxReadStatusLoading),
		string(notify.WxReadStatusProgressWarning),
		string(notify.WxReadStatusFailed),
	})
}

func TestAccessWebDeadlineExceededUpdatesFinished(t *testing.T) {
	recorder := resetWxReadTestState(t)
	accessWebWithCtx = func(context.Context, chromedp.Tasks, bool) error {
		return context.DeadlineExceeded
	}

	if err := accessWeb(); err != nil {
		t.Fatalf("accessWeb() err = %v, want nil", err)
	}
	assertStatuses(t, recorder.upserts, []string{
		string(notify.WxReadStatusLoading),
		string(notify.WxReadStatusFinished),
	})
}

func TestFindBookUpdatesBookFound(t *testing.T) {
	recorder := resetWxReadTestState(t)
	deviceCfg.FindBookAndClick = func(context.Context, string) (string, error) {
		return "found book", nil
	}

	if err := findBook().Do(context.Background()); err != nil {
		t.Fatalf("findBook() err = %v", err)
	}
	assertStatuses(t, recorder.upserts, []string{string(notify.WxReadStatusBookFound)})
	if bookTitle != "found book" {
		t.Fatalf("bookTitle = %s, want found book", bookTitle)
	}
}

func TestBeforeReadUpdatesReady(t *testing.T) {
	recorder := resetWxReadTestState(t)
	deviceCfg.BeforeRead = func(context.Context) error {
		return nil
	}

	if err := beforeRead().Do(context.Background()); err != nil {
		t.Fatalf("beforeRead() err = %v", err)
	}
	assertStatuses(t, recorder.upserts, []string{string(notify.WxReadStatusReady)})
}

func TestLoginUpdatesSuccessForCookieAndQRCodeFlows(t *testing.T) {
	t.Run("cookie login", func(t *testing.T) {
		recorder := resetWxReadTestState(t)
		checkLogin = func(context.Context) (bool, error) {
			return true, nil
		}

		if err := login().Do(context.Background()); err != nil {
			t.Fatalf("login() err = %v", err)
		}
		assertStatuses(t, recorder.upserts, []string{string(notify.WxReadStatusLoginSuccess)})
	})

	t.Run("qrcode login", func(t *testing.T) {
		recorder := resetWxReadTestState(t)
		checkLogin = func(context.Context) (bool, error) {
			return false, nil
		}
		doLoginAction = func() chromedp.ActionFunc {
			return func(context.Context) error {
				return nil
			}
		}

		if err := login().Do(context.Background()); err != nil {
			t.Fatalf("login() err = %v", err)
		}
		assertStatuses(t, recorder.upserts, []string{string(notify.WxReadStatusLoginSuccess)})
	})
}

func TestRenderLoginUpdatesLoginRequiredWithQRCode(t *testing.T) {
	recorder := resetWxReadTestState(t)
	deviceCfg.FetchLoginQrCode = func(context.Context) (string, error) {
		return "data:image/png;base64,encoded-qrcode", nil
	}

	if err := new(loginFlow).renderLogin(context.Background()); err != nil {
		t.Fatalf("renderLogin() err = %v", err)
	}
	assertStatuses(t, recorder.upserts, []string{string(notify.WxReadStatusLoginRequired)})
	if got := recorder.upserts[0].SubButtonURL; !strings.Contains(got, "data:image/png;base64,encoded-qrcode") {
		t.Fatalf("SubButtonURL = %s, want full qrcode data URL", got)
	}
	if got := recorder.upserts[0].QRCodeImageBase64; got != "encoded-qrcode" {
		t.Fatalf("QRCodeImageBase64 = %s, want encoded-qrcode", got)
	}
}

func TestLoginConfirmationTracksQRCodeRefresh(t *testing.T) {
	recorder := resetWxReadTestState(t)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct{ Text string }
		if r.Method != "POST" || r.URL.Path != "/send" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("unexpected iLink endpoint or authorization")
		}
		const want = `### 📚 微信读书

**登录状态已失效**

请在微信内完成登录确认。

[👉 点击确认登录](https://weread.qq.com/web/confirm?uid=first%29)

---

> 链接过期后请查看最新微信提醒或飞书二维码。`
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Text != want {
			t.Error("unexpected iLink request")
		}
		w.WriteHeader(502)
		w.Write([]byte(`{"status":"rejected","upstreamCode":-2}`))
	}))
	defer server.Close()
	t.Setenv("ILINK_GATEWAY_URL", server.URL)
	t.Setenv("ILINK_GATEWAY_TOKEN", "test")
	t.Setenv("RUNNER_TEMP", t.TempDir())
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_RUN_ID", "19")
	t.Setenv("GITHUB_RUN_ATTEMPT", "1")
	flow := loginFlow{wechat: notify.NewILinkClient(server.Client().Transport)}
	deviceCfg.IsInvalidLoginQrCode = func(context.Context) (bool, error) { return true, nil }
	refreshes := 0
	deviceCfg.RefreshLoginQrCode = func(context.Context) error { refreshes++; return nil }
	for i, tc := range []struct {
		link        string
		wantConfirm bool
	}{
		{"https://weread.qq.com/web/confirm?uid=", false},
		{"https://weread.qq.com/web/confirm?uid=first)", true},
		{"https://weread.qq.com/web/confirm?uid=second", true},
		{"https://example.org/web/confirm?uid=bad", false},
	} {
		matrix, err := qrcode.NewQRCodeWriter().EncodeWithoutHint(tc.link, gozxing.BarcodeFormat_QR_CODE, 180, 180)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, matrix); err != nil {
			t.Fatal(err)
		}
		encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
		if i == 1 {
			// 第一次点击后仍拿到旧图，下轮失效提示已消失，但应继续取新图。
			if err := flow.qrcodeRefresh(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(recorder.upserts) != 1 {
				t.Fatal("stale QR republished")
			}
			deviceCfg.IsInvalidLoginQrCode = func(context.Context) (bool, error) { return false, nil }
		}
		deviceCfg.FetchLoginQrCode = func(context.Context) (string, error) { return "data:image/png;base64," + encoded, nil }
		run := flow.qrcodeRefresh
		if i == 0 {
			run = flow.renderLogin
		}
		if err := run(context.Background()); err != nil {
			t.Fatal(err)
		}
		flow.tasks.Wait()
		if i == 1 {
			if refreshes != 1 {
				t.Fatal("clicked refresh twice")
			}
			deviceCfg.IsInvalidLoginQrCode = func(context.Context) (bool, error) { return true, nil }
		}
		card := recorder.upserts[len(recorder.upserts)-1]
		if strings.Contains(card.Content, "刷新会话") != (i >= 1) {
			t.Fatalf("step %d: unexpected WeChat recovery hint", i)
		}
		if card.QRCodeImageBase64 != encoded {
			t.Fatal("missing current QR image")
		}
		if tc.wantConfirm {
			if card.SubButtonURL != tc.link || card.SubButtonText != "打开登录确认页" {
				t.Fatalf("step %d: expected current confirmation link", i)
			}
		} else if !strings.HasPrefix(card.SubButtonURL, "https://ximplez.github.io/base64-image-viewer/") {
			t.Fatal("expected QR viewer fallback")
		}
	}
	flow.tasks.Wait()
	if calls.Load() != 1 {
		t.Fatalf("expected one request, got %d", calls.Load())
	}
	// 命令重试会重新创建客户端，但共享同一个 runner 临时目录。
	notifier = nil
	retry := loginFlow{wechat: notify.NewILinkClient(server.Client().Transport)}
	retry.sendLoginLink(context.Background(), "https://weread.qq.com/web/confirm?uid=retry")
	retry.tasks.Wait()
	if calls.Load() != 1 {
		t.Fatal("command retry sent a duplicate")
	}
	t.Setenv("GITHUB_RUN_ATTEMPT", "2")
	next := loginFlow{wechat: notify.NewILinkClient(server.Client().Transport)}
	next.sendLoginLink(context.Background(), "https://weread.qq.com/web/confirm?uid=first)")
	next.tasks.Wait()
	if calls.Load() != 2 {
		t.Fatal("new run without Feishu should still notify WeChat")
	}
}

func TestLoginRefreshDeliveryBudget(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body struct{ Text string }
		if json.NewDecoder(r.Body).Decode(&body) != nil || n > 3 ||
			!strings.Contains(body.Text, "?uid="+[]string{"first", "second", "third"}[n-1]+")") {
			t.Errorf("unexpected login notification %d", n)
		}
		if n == 2 {
			w.WriteHeader(502)
			w.Write([]byte(`{"status":"unknown"}`))
			return
		}
		w.Write([]byte(`{"status":"accepted"}`))
	}))
	defer server.Close()
	t.Setenv("ILINK_GATEWAY_URL", server.URL)
	t.Setenv("ILINK_GATEWAY_TOKEN", "test")
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_RUN_ID", "21")
	t.Setenv("GITHUB_RUN_ATTEMPT", "1")
	t.Setenv("RUNNER_TEMP", t.TempDir())
	client := notify.NewILinkClient(server.Client().Transport)
	send := func(f *loginFlow, ctx context.Context, uid string) {
		f.sendLoginLink(ctx, "https://weread.qq.com/web/confirm?uid="+uid)
		f.tasks.Wait()
	}
	ctx := context.Background()
	flow := &loginFlow{wechat: client}
	send(flow, ctx, "first")
	send(flow, ctx, "first")
	send(flow, ctx, "second")
	retry := &loginFlow{wechat: client}
	send(retry, ctx, "second")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	send(retry, cancelled, "cancelled")
	send(retry, ctx, "third")
	send(retry, ctx, "fourth")
	if calls.Load() != 3 {
		t.Fatalf("got %d calls, want three distinct links", calls.Load())
	}
}

func TestStartReadUpdatesReadingAndProgress(t *testing.T) {
	recorder := resetWxReadTestState(t)
	endChecks := 0
	deviceCfg.GetCatalogInfo = func(context.Context) (*device_cfg.CatalogInfo, error) {
		return &device_cfg.CatalogInfo{}, nil
	}
	deviceCfg.StartRead = func(context.Context) error {
		return nil
	}
	deviceCfg.IsEndPage = func(context.Context) (bool, error) {
		endChecks++
		return endChecks >= 2, nil
	}
	deviceCfg.NextPage = func(context.Context) error {
		return nil
	}

	if err := startRead().Do(context.Background()); err != nil {
		t.Fatalf("startRead() err = %v", err)
	}
	assertStatuses(t, recorder.upserts, []string{string(notify.WxReadStatusReading)})
	assertStatuses(t, recorder.progress, []string{string(notify.WxReadStatusReading)})
	if !finishedBook {
		t.Fatal("finishedBook = false, want true")
	}
	if totalReadPageCnt != 1 {
		t.Fatalf("totalReadPageCnt = %d, want 1", totalReadPageCnt)
	}
}

func TestStartReadFailureUpdatesProgressWarning(t *testing.T) {
	recorder := resetWxReadTestState(t)
	deviceCfg.GetCatalogInfo = func(context.Context) (*device_cfg.CatalogInfo, error) {
		return &device_cfg.CatalogInfo{}, nil
	}
	deviceCfg.StartRead = func(context.Context) error {
		return errors.New("read failed")
	}

	err := startRead().Do(context.Background())

	if err == nil {
		t.Fatal("startRead() err = nil, want error")
	}
	assertStatuses(t, recorder.upserts, []string{
		string(notify.WxReadStatusReading),
		string(notify.WxReadStatusProgressWarning),
	})
}

func assertStatuses(t *testing.T, messages []notify.CardMessage, want []string) {
	t.Helper()

	var got []string
	for _, message := range messages {
		got = append(got, message.Status)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statuses = %#v, want %#v", got, want)
	}
}
