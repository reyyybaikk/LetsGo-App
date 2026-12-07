package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestWhacenterClientSendsFormEncodedMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q; want POST", r.Method)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
			t.Errorf("Content-Type = %q", got)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		form, err := url.ParseQuery(string(raw))
		if err != nil {
			t.Fatalf("parse request form: %v", err)
		}
		for key, want := range map[string]string{
			"device_id": "test-device",
			"number":    "6280000000000",
			"message":   "TUG-3 dan TUG-4 terbit",
		} {
			if got := form.Get(key); got != want {
				t.Errorf("%s = %q; want %q", key, got, want)
			}
		}
		_, _ = io.WriteString(w, `{"success":true}`)
	}))
	defer server.Close()

	client := newWhacenterClient(WhatsAppConfig{
		DeviceID:  "test-device",
		Recipient: "+6280000000000",
	})
	client.client = server.Client()
	client.endpoint = server.URL
	if err := client.send(context.Background(), "TUG-3 dan TUG-4 terbit"); err != nil {
		t.Fatalf("send() error = %v", err)
	}
}

func TestWhacenterClientReportsProviderFailures(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
	}{
		{name: "http error", statusCode: http.StatusBadGateway, body: "unavailable"},
		{name: "provider error", statusCode: http.StatusOK, body: `{"success":false}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.statusCode)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()

			client := newWhacenterClient(WhatsAppConfig{DeviceID: "test-device", Recipient: "6280000000000"})
			client.client = server.Client()
			client.endpoint = server.URL
			if err := client.send(context.Background(), "test"); err == nil {
				t.Fatal("send() expected failure")
			}
		})
	}
}

func TestWhacenterResponseRejected(t *testing.T) {
	if !whacenterResponseRejected([]byte(`{"status":"failed"}`)) {
		t.Fatal("failed status should be rejected")
	}
	if whacenterResponseRejected([]byte(`{"success":true}`)) {
		t.Fatal("successful response should not be rejected")
	}
}
