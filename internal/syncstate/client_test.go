package syncstate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientPushAndPull(t *testing.T) {
	var pushed Batch
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/batches", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodPost:
			if err := json.NewDecoder(r.Body).Decode(&pushed); err != nil {
				t.Errorf("decode body: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case http.MethodGet:
			if got := r.URL.Query().Get("after"); got != "12" {
				t.Errorf("after = %q", got)
			}
			_, _ = w.Write([]byte(`{"batches":[{"id":13,"deviceId":"dev-a","seq":2,"nonce":"n","ciphertext":"c"},{"id":15,"deviceId":"dev-b","seq":1,"nonce":"n2","ciphertext":"c2"}],"cursor":14}`))
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/", AuthToken: "tok", HTTP: srv.Client()}
	in := Batch{DeviceID: "dev-a", Seq: 2, Nonce: "n", Ciphertext: "c"}
	if err := c.Push(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if pushed.DeviceID != "dev-a" || pushed.Seq != 2 || pushed.Nonce != "n" || pushed.Ciphertext != "c" {
		t.Fatalf("pushed = %+v", pushed)
	}
	batches, cursor, err := c.Pull(context.Background(), 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 || batches[0].ID != 13 || batches[1].ID != 15 {
		t.Fatalf("batches = %+v", batches)
	}
	if cursor != 15 {
		t.Fatalf("cursor = %d, want 15", cursor)
	}
}

func TestClientErrorMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/v1/batches") && r.Header.Get("Authorization") == "Bearer bad" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()
	bad := &Client{BaseURL: srv.URL, AuthToken: "bad", HTTP: srv.Client()}
	if err := bad.Push(context.Background(), Batch{DeviceID: "d", Seq: 1, Nonce: "n", Ciphertext: "c"}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("push err = %v, want ErrUnauthorized", err)
	}
	if _, _, err := bad.Pull(context.Background(), 0); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("pull err = %v, want ErrUnauthorized", err)
	}
	good := &Client{BaseURL: srv.URL, AuthToken: "good", HTTP: srv.Client()}
	if _, _, err := good.Pull(context.Background(), 0); err == nil || errors.Is(err, ErrUnauthorized) || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("server error = %v", err)
	}
	closed := &Client{BaseURL: "http://127.0.0.1:1", AuthToken: "good", HTTP: srv.Client()}
	if _, _, err := closed.Pull(context.Background(), 0); err == nil {
		t.Fatal("network error expected")
	}
}
