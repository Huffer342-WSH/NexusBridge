package core

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"nexusbridge/internal/qbittorrent"
)

type recheckTransport func(*http.Request) (*http.Response, error)

func (f recheckTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestRecoveryRecheckEvidence 使用虚拟时间覆盖完整重试窗口，避免依赖机器调度碰巧看到 checking。
func TestRecoveryRecheckEvidence(t *testing.T) {
	const hash = "0123456789012345678901234567890123456789"
	full := qbittorrent.TorrentInfo{Hash: hash, AddedOn: 1, State: "stoppedUP", Progress: 1, CompletionOn: 100, Completed: 512, TotalSize: 512}
	missing := qbittorrent.TorrentInfo{Hash: hash, AddedOn: 1, State: "missingFiles", AmountLeft: 512, TotalSize: 512, CompletionOn: -1}
	downloaded := full
	downloaded.DownloadedSession = 512
	for _, tc := range []struct {
		name         string
		before       qbittorrent.TorrentInfo
		after        qbittorrent.TorrentInfo
		briefCheck   bool
		resetPieces  bool
		wantVerified bool
		wantAttempts int
	}{
		{name: "跳过初检后持续完整", before: full, after: full, wantAttempts: 3},
		{name: "短暂校验", before: full, after: full, briefCheck: true, wantVerified: true, wantAttempts: 1},
		{name: "任务始终完整但分片清零后重建", before: full, after: full, resetPieces: true, wantVerified: true, wantAttempts: 1},
		{name: "缺失文件无下载即校验完成", before: missing, after: full, wantVerified: true, wantAttempts: 1},
		{name: "下载补完不是校验证据", before: missing, after: downloaded, wantAttempts: 3},
		{name: "损坏数据保持暂停", before: missing, after: qbittorrent.TorrentInfo{Hash: hash, AddedOn: 1, State: "stoppedDL", AmountLeft: 512}, wantAttempts: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var triggered time.Time
				var attempts int
				transport := recheckTransport(func(r *http.Request) (*http.Response, error) {
					var body []byte
					switch r.URL.Path {
					case "/api/v2/torrents/info":
						info := tc.before
						if !triggered.IsZero() {
							info = tc.after
							elapsed := time.Since(triggered)
							if tc.briefCheck && elapsed >= 15*time.Millisecond && elapsed < 100*time.Millisecond {
								info.State = "checkingUP"
							}
						}
						body, _ = json.Marshal([]qbittorrent.TorrentInfo{info})
					case "/api/v2/torrents/properties":
						body = []byte(`{"pieces_num":1,"pieces_have":1}`)
						if tc.resetPieces && !triggered.IsZero() && time.Since(triggered) < 100*time.Millisecond {
							body = []byte(`{"pieces_num":1,"pieces_have":0}`)
						}
					case "/api/v2/torrents/recheck":
						attempts++
						triggered = time.Now()
					case "/api/v2/torrents/stop":
					default:
						t.Fatalf("意外操作 %s", r.URL.Path)
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
				})
				qb, err := qbittorrent.NewWithTransport(qbittorrent.Config{URL: "http://qb.invalid", AuthMode: "api_key", APIKey: "fixture"}, transport)
				if err != nil {
					t.Fatal(err)
				}
				_, tries, err := verifyRecoveredTorrent(t.Context(), qb, hash, 1)
				if (err == nil) != tc.wantVerified || tries != tc.wantAttempts || attempts != tc.wantAttempts {
					t.Fatalf("校验结果错误，触发 %d 次，报告 %d 次：%v", attempts, tries, err)
				}
			})
		})
	}
}

// TestRecoveryRecheckIdentityLoss 验证强制校验刚开始就丢失身份时不会进入下一轮重试。
func TestRecoveryRecheckIdentityLoss(t *testing.T) {
	const hash = "0123456789012345678901234567890123456789"
	for _, gone := range []bool{false, true} {
		name := "同哈希替换"
		if gone {
			name = "消失"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				checks := 0
				transport := recheckTransport(func(r *http.Request) (*http.Response, error) {
					var body []byte
					switch r.URL.Path {
					case "/api/v2/torrents/info":
						items := []qbittorrent.TorrentInfo{{Hash: hash, AddedOn: 1, State: "stoppedDL"}}
						if checks > 0 {
							items[0].AddedOn = 2
							if gone {
								items = items[:0]
							}
						}
						body, _ = json.Marshal(items)
					case "/api/v2/torrents/recheck":
						checks++
					default:
						t.Fatalf("身份丢失后意外请求：%s", r.URL.Path)
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
				})
				qb, err := qbittorrent.NewWithTransport(qbittorrent.Config{URL: "http://qb.invalid", AuthMode: "api_key", APIKey: "fixture"}, transport)
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				_, attempts, err := verifyRecoveredTorrent(t.Context(), qb, hash, 1)
				if !errors.Is(err, errRecoveryTorrentReplaced) || attempts != 1 || checks != 1 || time.Since(start) != 0 {
					t.Fatalf("身份丢失后没有立即终止：%d/%d %v", checks, attempts, err)
				}
			})
		})
	}
}
