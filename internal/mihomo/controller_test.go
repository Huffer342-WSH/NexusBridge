package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDetectAndProbeController(t *testing.T) {
	for _, tc := range []struct{ explicit, raw, want string }{
		{"", "", "http://127.0.0.1:9090"},
		{"", "external-controller: 0.0.0.0:9500", "http://127.0.0.1:9500"},
		{"host:9191", "external-controller: 0.0.0.0:9500", "http://host:9191"},
		{"", "mixed-port: 7890", "http://127.0.0.1:7890"},
	} {
		got, err := DetectAddress(tc.explicit, byteOrNil(tc.raw))
		if err != nil || got != tc.want {
			t.Fatal(got, err)
		}
	}
	proxy, _ := NewController("localhost:7890", "")
	if r, err := proxy.Probe(t.Context()); err != nil || r.Status != "configure_controller" {
		t.Fatal(r, err)
	}
	for _, addr := range []string{"https://u:p@host:8080", "http://host", "http://host:123/p", "ftp://host:22", "host:0", "http://host:80?secret=1"} {
		if _, err := NewController(addr, ""); err == nil {
			t.Fatal("错误接受地址", addr)
		}
	}
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer other.Close()
	for _, mode := range []string{"auth", "redirect", "wrong", "ok", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "auth":
					w.WriteHeader(401)
					return
				case "redirect":
					http.Redirect(w, r, other.URL, 302)
					return
				case "timeout":
					<-r.Context().Done()
					return
				}
				if r.URL.Path == "/version" {
					fmt.Fprint(w, `{"version":"v1.19.29"}`)
					return
				}
				if r.URL.Path != "/configs" || mode == "wrong" {
					fmt.Fprint(w, `{}`)
					return
				}
				fmt.Fprint(w, `{"mode":"rule"}`)
			}))
			defer s.Close()
			c, _ := NewController(s.URL, "sensitive")
			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			got, err := c.Probe(ctx)
			switch mode {
			case "ok":
				if err != nil || got.Status != "connected" {
					t.Fatal(got, err)
				}
			case "auth":
				if err != nil || got.Status != "auth_required" {
					t.Fatal(got, err)
				}
			case "timeout":
				if !errors.Is(err, ErrTimeout) {
					t.Fatal(err)
				}
			default:
				if err == nil {
					t.Fatal("错误识别控制器")
				}
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatal("跟随了重定向")
	}
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer tls.Close()
	c, _ := NewController(tls.URL, "")
	if _, err := c.Probe(t.Context()); err == nil || hits.Load() != 0 {
		t.Fatal("未拒绝自签名证书")
	}
}

func byteOrNil(s string) []byte {
	if s == "" {
		return nil
	}
	return []byte(s)
}

func TestControllerReloadAndRefresh(t *testing.T) {
	var refreshed atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "PUT /configs":
			var body map[string]string
			if r.URL.Query().Get("force") != "true" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["path"] != "/peer/config.yml" {
				t.Error("对端路径错误")
			}
			w.WriteHeader(204)
		case "GET /providers/proxies":
			nodes := "[]"
			if refreshed.Load() {
				nodes = "[{}]"
			}
			fmt.Fprintf(w, `{"providers":{"A B":{"vehicleType":"HTTP","updatedAt":"2026-01-01T00:00:00Z","proxies":%s},"default":{"vehicleType":"Compatible","proxies":[{}]}}}`, nodes)
		case "GET /proxies":
			fmt.Fprint(w, `{"proxies":{"group":{}}}`)
		case "PUT /providers/proxies/A B":
			refreshed.Store(true)
			w.WriteHeader(204)
		default:
			t.Error("意外请求", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	c, _ := NewController(s.URL, "key")
	if err := c.Reload(t.Context(), "/peer/config.yml"); err != nil {
		t.Fatal(err)
	}
	want := Inventory{Providers: []Provider{{Name: "A B"}}, Groups: []string{"group"}}
	if err := c.Verify(t.Context(), want); !errors.Is(err, ErrNoNodes) {
		t.Fatal("204 后未发现零节点", err)
	}
	p, err := c.Refresh(t.Context(), "A B")
	if err != nil || p.Nodes != 1 || p.UpdatedAt == "" {
		t.Fatal(p, err)
	}
	if err = c.Verify(t.Context(), want); err != nil {
		t.Fatal(err)
	}
	want.Groups = []string{"missing"}
	if err = c.Verify(t.Context(), want); !errors.Is(err, ErrMismatch) {
		t.Fatal(err)
	}
}
