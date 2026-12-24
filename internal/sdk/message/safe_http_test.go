package message

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateNotifyURL(t *testing.T) {
	t.Setenv("BH_BLOCK_INTRANET_NOTIFY", "")

	blocked := []string{
		"file:///etc/passwd",
		"gopher://127.0.0.1:6379/_INFO",
		"http://169.254.169.254/latest/meta-data/",
		"http://[fe80::1]/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://0.0.0.0:8080/",
		"http://[::]:8080/",
		"http://224.0.0.1/",
		"http:///no-host",
	}

	for _, raw := range blocked {
		if _, err := ValidateNotifyURL(raw); err == nil {
			t.Fatalf("expected %q to be blocked, got nil error", raw)
		}
	}

	// 默认允许自托管局域网/环回地址
	allowedByDefault := []string{
		"http://127.0.0.1:8080/message",
		"http://192.168.1.10:8080/hook",
		"https://api.day.app/push",
	}
	for _, raw := range allowedByDefault {
		if _, err := ValidateNotifyURL(raw); err != nil {
			t.Fatalf("expected %q to be allowed by default, got error: %v", raw, err)
		}
	}

	// 开启 BH_BLOCK_INTRANET_NOTIFY 时拦截环回与私网地址
	t.Setenv("BH_BLOCK_INTRANET_NOTIFY", "true")
	for _, raw := range []string{"http://127.0.0.1:8080", "http://10.0.0.5", "http://192.168.1.10", "http://[::1]:8080"} {
		if _, err := ValidateNotifyURL(raw); err == nil {
			t.Fatalf("expected %q to be blocked when BH_BLOCK_INTRANET_NOTIFY=true", raw)
		}
	}
}

func TestSafeHTTPClientBlocksRedirectToMetadata(t *testing.T) {
	t.Setenv("BH_BLOCK_INTRANET_NOTIFY", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()

	client := NewSafeHTTPClient(5 * time.Second)
	resp, err := client.Get(srv.URL)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "redirect blocked") {
		t.Fatalf("expected redirect blocked error, got: %v", err)
	}
}

func TestChannelsDoNotLeakRawErrorBody(t *testing.T) {
	t.Setenv("BH_BLOCK_INTRANET_NOTIFY", "")
	const secretMarker = "AWS_SECRET_ACCESS_KEY_LEAK_TEST"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(secretMarker))
	}))
	defer srv.Close()

	cases := []struct {
		name string
		call func() error
	}{
		{
			name: "gotify",
			call: func() error {
				_, err := (&Gotify{Url: srv.URL, Token: "t"}).Request("title", "body")
				return err
			},
		},
		{
			name: "ntfy",
			call: func() error {
				_, err := (&Ntfy{Url: srv.URL, Topic: "test"}).Request("title", "body")
				return err
			},
		},
		{
			name: "pushme",
			call: func() error {
				_, err := (&PushMe{URL: srv.URL, PushKey: "k"}).Request("title", "body")
				return err
			},
		},
		{
			name: "custom",
			call: func() error {
				_, err := (&CustomWebhook{}).Request(srv.URL, `{"msg":"hi"}`, nil)
				return err
			},
		},
		{
			name: "bark",
			call: func() error {
				_, err := (&Bark{Server: srv.URL, PushKey: "k"}).Request("title", "body", nil)
				return err
			},
		},
		{
			name: "vocechat",
			call: func() error {
				_, err := (&VoceChat{Server: srv.URL, APIKey: "k", TargetID: "1"}).Request("title", "body")
				return err
			},
		},
	}

	for _, tc := range cases {
		err := tc.call()
		if err == nil {
			t.Fatalf("%s: expected error on 500 response, got nil", tc.name)
		}
		if strings.Contains(err.Error(), secretMarker) {
			t.Fatalf("%s: error leaked raw response body: %v", tc.name, err)
		}
	}
}
