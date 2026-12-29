package message

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestParseWxPusherResponse(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		wantErr string
	}{
		{"uid", `{"code":1000,"data":[{"uid":"UID_demo","code":1000}]}`, ""},
		{"uid and topic", `{"code":1000,"success":true,"data":[{"code":1000,"success":true},{"topicId":42,"code":1000}]}`, ""},
		{"partial", `{"code":1000,"success":true,"data":[{"code":1000},{"topicId":42,"code":1002,"status":"secret"}]}`, "1/2 targets not accepted (first: #2, code: 1002)"},
		{"all rejected", `{"code":1000,"data":[{"uid":"secret","code":1002},{"code":1001}]}`, "2/2"},
		{"request rejected", `{"code":1001,"msg":"secret","data":[{"code":1000}]}`, "1001"},
		{"request flag", `{"code":1000,"success":false,"data":[{"code":1000}]}`, "success=false"},
		{"missing request code", `{"success":true,"data":[{"code":1000}]}`, "missing code"},
		{"target flag", `{"code":1000,"data":[{"code":1000,"success":false}]}`, "success=false"},
		{"missing results", `{"code":1000}`, "missing target results"},
		{"empty results", `{"code":1000,"data":[]}`, "missing target results"},
		{"null target", `{"code":1000,"data":[null]}`, "1/1"},
		{"missing target code", `{"code":1000,"data":[{"success":true}]}`, "1/1"},
		{"bad result type", `{"code":1000,"data":"secret"}`, "invalid response"},
		{"invalid JSON", `{"code":1000,"secret"`, "invalid response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}
			got, err := parseWxPusherResponse(resp)
			if tc.wantErr == "" {
				if err != nil || got != tc.body {
					t.Fatalf("response = %q, error = %v", got, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
			if got != "" || strings.Contains(err.Error(), "secret") {
				t.Fatal("unexpected raw response on failure")
			}
		})
	}
}

func TestWxPusherHTTPError(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusBadGateway,
		Body:       io.NopCloser(strings.NewReader(`{"code":1000,"data":[{"code":1000}]}`)),
	}
	got, err := parseWxPusherResponse(resp)
	if got != "" || err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("response = %q, error = %v", got, err)
	}
}
