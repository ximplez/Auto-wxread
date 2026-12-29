package notify

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestILinkDelivery(t *testing.T) {
	t.Setenv("ILINK_GATEWAY_URL", "")
	t.Setenv("ILINK_GATEWAY_TOKEN", "")
	if NewILinkClient(nil) != nil {
		t.Fatal("unconfigured client enabled")
	}
	t.Setenv("ILINK_GATEWAY_TOKEN", "test")
	t.Setenv("ILINK_GATEWAY_URL", "http://example.org")
	if NewILinkClient(nil) != nil {
		t.Fatal("insecure origin accepted")
	}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok/send":
			w.Write([]byte(`{"status":"accepted"}`))
		case "/redirect/send":
			http.Redirect(w, r, "/ok/send", http.StatusTemporaryRedirect)
		case "/rejected/send":
			w.WriteHeader(502)
			w.Write([]byte(`{"status":"rejected","upstreamCode":-2,"message":"private"}`))
		default:
			w.Write([]byte(`{"status":"unknown"}`))
		}
	}))
	defer s.Close()
	for _, path := range []string{"ok", "redirect", "unknown", "rejected"} {
		t.Setenv("ILINK_GATEWAY_URL", s.URL+"/"+path)
		client := NewILinkClient(s.Client().Transport)
		err := client.Send(context.Background(), "private")
		if (err == nil) != (path == "ok") {
			t.Fatalf("%s: %v", path, err)
		}
		if err != nil && strings.Contains(err.Error(), "private") {
			t.Fatal("leaked payload")
		}
		if path == "rejected" && !strings.Contains(err.Error(), "-2") {
			t.Fatal("lost upstream code")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := NewILinkClient(s.Client().Transport).Send(ctx, "private"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}
