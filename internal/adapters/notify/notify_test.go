package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNotify(t *testing.T) {
	var got map[string]string
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
	}))

	if err := New(server.URL, "", "").Notify(context.Background(), "hola"); err != nil || got["text"] != "hola" {
		t.Fatalf("sent %v, error %v", got, err)
	}
	status = http.StatusBadRequest
	if err := New(server.URL, "", "").Notify(context.Background(), "hola"); err == nil {
		t.Error("a rejected message must be reported")
	}
	server.Close()
	if err := New(server.URL+"/secret-token", "", "").Notify(context.Background(), "hola"); err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Errorf("the address must stay out of errors: %v", err)
	}
	if New("", "token-without-chat", "") != nil {
		t.Error("nothing is configured, there should be no notifier")
	}
}
