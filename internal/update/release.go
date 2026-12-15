// Package update manages the program itself, independently of site revisions.
// Only the host CLI can switch binaries. The web process cannot choose URLs,
// install paths, service commands or release versions.
package update

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const Version = "v0.2-dev.5"
const manifestURL = "https://caizhongrui.github.io/qingdun-waf/updates.json"
const maxBundle = 256 << 20

type Release struct {
	Version string `json:"version"`
	SHA     string `json:"sha256"`
	Size    int64  `json:"size"`
	Config  int    `json:"configSchema"`
	Events  int    `json:"eventSchema"`
}

var tagRE = regexp.MustCompile(`^v(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})(?:\.(0|[1-9][0-9]{0,7})|-dev(?:\.([1-9][0-9]{0,7}))?)$`)
var hashRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (r Release) validate() error {
	if !tagRE.MatchString(r.Version) || !hashRE.MatchString(r.SHA) || r.Size <= 0 || r.Size > maxBundle || r.Config < 1 || r.Events < 1 {
		return errors.New("升级清单无效，未执行更新")
	}
	return nil
}

// Compare numeric components. Never move a stable install onto a preview.
func Newer(latest, current string) bool {
	a, b := tagRE.FindStringSubmatch(latest), tagRE.FindStringSubmatch(current)
	if a == nil || b == nil || a[3] == "" && b[3] != "" {
		return false
	}
	for i := 1; i < len(a); i++ {
		if i == 3 && (a[i] == "") != (b[i] == "") {
			return a[i] != ""
		}
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}
func (r Release) Compatible() bool { return r.Config == 7 && r.Events == 3 }

func get(ctx context.Context, url string, w io.Writer, limit int64, redirect bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := http.Client{CheckRedirect: func(next *http.Request, prior []*http.Request) error {
		if !redirect || len(prior) >= 6 || next.URL.Scheme != "https" || next.URL.User != nil {
			return errors.New("禁止的下载跳转")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("无法连接轻盾发布源，请检查网络后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("发布源返回 HTTP %d，请稍后重试", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return errors.New("下载内容超过限制")
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return errors.New("下载内容超过限制")
	}
	return nil
}

func Latest(parent context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	var buf strings.Builder
	var r Release
	if err := get(ctx, manifestURL, &buf, 4096, false); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(buf.String()), &r); err != nil {
		return r, errors.New("无法解析升级清单")
	}
	return r, r.validate()
}
func (r Release) download(ctx context.Context, stage string) (string, error) {
	if err := r.validate(); err != nil {
		return "", err
	}
	url := "https://github.com/caizhongrui/qingdun-waf/releases/download/" + r.Version + "/qingdun-waf.zip"
	sources := []string{url}
	if os.Getenv("QD_GITHUB_PROXY") == "1" {
		sources = []string{"https://gh-proxy.com/" + url, "https://ghproxy.net/" + url, url}
	}
	file := filepath.Join(stage, "bundle.zip")
	var err error
	for _, source := range sources {
		f, e := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e != nil {
			return "", e
		}
		attempt, cancel := context.WithTimeout(ctx, 15*time.Minute)
		err = get(attempt, source, f, r.Size, true)
		cancel()
		if e = f.Close(); err == nil {
			err = e
		}
		if err == nil {
			err = verify(file, r.SHA, r.Size)
		}
		if err == nil {
			return file, nil
		}
	}
	return "", err
}

func verify(file, hash string, size int64) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxBundle+1))
	if err != nil {
		return err
	}
	if !hashRE.MatchString(hash) || n > maxBundle || n == 0 || size > 0 && n != size || hex.EncodeToString(h.Sum(nil)) != hash {
		return errors.New("安装包大小或 SHA-256 校验失败，未停止服务")
	}
	return nil
}

func member(platform, arch string) string {
	if platform == "windows" {
		return "waf.exe"
	}
	if platform == "darwin" {
		return "artifacts/macos/waf"
	}
	return "artifacts/" + arch + "/waf"
}
func hostMember() string { return member(runtime.GOOS, runtime.GOARCH) }

// Extract exact entries to paths chosen by the caller. Never unpack the
// archive over the customer's .env, data, service or Compose files.
func extract(file string, entries map[string]string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	for name, dest := range entries {
		f, err := z.Open("qingdun/" + name)
		if err != nil {
			return fmt.Errorf("缺少升级文件 %s", name)
		}
		err = writeNew(dest, f, 0755, 128<<20)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
