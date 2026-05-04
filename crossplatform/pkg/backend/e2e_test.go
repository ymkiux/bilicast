package backend

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type envelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *APIError       `json:"error"`
}

func TestEndToEndControlAndProxy(t *testing.T) {
	t.Setenv("BILICAST_ALLOW_MOCK_DEVICE", "1")

	body := []byte("0123456789abcdef")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		if r.Header.Get("Range") == "" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}
		start, end := parseRange(t, r.Header.Get("Range"), len(body))
		w.Header().Set("Content-Range", "bytes "+strconv.Itoa(start)+"-"+strconv.Itoa(end)+"/"+strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body[start : end+1])
	}))
	defer upstream.Close()

	proxyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	proxyAddr := proxyLn.Addr().String()

	svc, err := NewService(ServiceOptions{
		ConfigPath:  filepath.Join(t.TempDir(), "config.json"),
		ControlAddr: "127.0.0.1:0",
		ProxyAddr:   proxyAddr,
		PublicHost:  proxyAddr,
	})
	if err != nil {
		t.Fatal(err)
	}

	proxySrv := httptest.NewUnstartedServer(svc.ProxyHandler())
	proxySrv.Listener = proxyLn
	proxySrv.Start()
	defer proxySrv.Close()

	controlLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	controlSrv := httptest.NewUnstartedServer(svc.ControlHandler())
	controlSrv.Listener = controlLn
	controlSrv.Start()
	defer controlSrv.Close()

	token := getToken(t, controlSrv.URL)

	refreshRes := doJSON(t, http.MethodPost, controlSrv.URL+APIPrefix+"/devices/refresh", token, nil)
	if refreshRes.OK != true {
		t.Fatalf("refresh ok=%v err=%v", refreshRes.OK, refreshRes.Error)
	}

	devicesRes := doJSON(t, http.MethodGet, controlSrv.URL+APIPrefix+"/devices", token, nil)
	if !bytes.Contains(devicesRes.Data, []byte(`"id":"mock-tv"`)) {
		t.Fatalf("devices missing mock-tv: %s", string(devicesRes.Data))
	}

	castPayload := map[string]any{
		"deviceId": "mock-tv",
		"pageUrl":  "https://www.bilibili.com/video/BV1xx411c7mD",
		"title":    "demo",
		"candidates": []map[string]any{
			{"url": upstream.URL, "kind": "mp4", "quality": 64},
		},
	}
	castRes := doJSON(t, http.MethodPost, controlSrv.URL+APIPrefix+"/cast", token, castPayload)
	if castRes.OK != true {
		t.Fatalf("cast ok=%v err=%v", castRes.OK, castRes.Error)
	}
	var castData struct {
		StreamURL string `json:"streamUrl"`
	}
	if err := json.Unmarshal(castRes.Data, &castData); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(castData.StreamURL, proxyAddr) {
		t.Fatalf("unexpected streamUrl=%q proxyAddr=%q", castData.StreamURL, proxyAddr)
	}

	full := mustRead(t, mustDo(t, mustReq(t, http.MethodGet, castData.StreamURL)))
	if !bytes.Equal(full, body) {
		t.Fatalf("full body mismatch got=%q want=%q", string(full), string(body))
	}

	rangeReq, _ := http.NewRequest(http.MethodGet, castData.StreamURL, nil)
	rangeReq.Header.Set("Range", "bytes=0-3")
	rangeRes := mustDo(t, rangeReq)
	if rangeRes.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status=%d", rangeRes.StatusCode)
	}
	rangeBody := mustRead(t, rangeRes)
	if string(rangeBody) != "0123" {
		t.Fatalf("range body=%q", string(rangeBody))
	}

	stopPayload := map[string]any{"deviceId": "mock-tv"}
	stopRes := doJSON(t, http.MethodPost, controlSrv.URL+APIPrefix+"/cast/stop", token, stopPayload)
	if stopRes.OK != true {
		t.Fatalf("stop ok=%v err=%v", stopRes.OK, stopRes.Error)
	}

	notFound := mustDo(t, mustReq(t, http.MethodGet, castData.StreamURL))
	if notFound.StatusCode != http.StatusNotFound {
		t.Fatalf("after stop status=%d", notFound.StatusCode)
	}
	_ = notFound.Body.Close()
}

func getToken(t *testing.T, base string) string {
	t.Helper()
	res := doJSON(t, http.MethodGet, base+APIPrefix+"/pairing/token", "", nil)
	if res.OK != true {
		t.Fatalf("token ok=%v err=%v", res.OK, res.Error)
	}
	var data struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(res.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.Token == "" {
		t.Fatal("empty token")
	}
	return data.Token
}

func doJSON(t *testing.T, method, url, token string, body any) envelope {
	t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, url, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-BiliCast-Token", token)
	}
	resp := mustDo(t, req)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out envelope
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode failed status=%d body=%q", resp.StatusCode, string(raw))
	}
	if !out.OK && out.Error == nil {
		t.Fatalf("missing error status=%d body=%q", resp.StatusCode, string(raw))
	}
	return out
}

func mustReq(t *testing.T, method, url string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func mustDo(t *testing.T, req *http.Request) *http.Response {
	t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func mustRead(t *testing.T, res *http.Response) []byte {
	t.Helper()
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func parseRange(t *testing.T, value string, size int) (int, int) {
	t.Helper()
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "bytes=") {
		t.Fatalf("bad range: %q", value)
	}
	parts := strings.Split(strings.TrimPrefix(value, "bytes="), "-")
	if len(parts) != 2 {
		t.Fatalf("bad range: %q", value)
	}
	start, err := strconv.Atoi(parts[0])
	if err != nil {
		t.Fatalf("bad range: %q", value)
	}
	end, err := strconv.Atoi(parts[1])
	if err != nil {
		t.Fatalf("bad range: %q", value)
	}
	if start < 0 || end < start || end >= size {
		t.Fatalf("bad range bounds: %q", value)
	}
	return start, end
}
