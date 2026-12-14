package connect

import (
	"embed"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed win_njs/*
var winAssets embed.FS

func init() { windowsAssets = winAssets }

// Do not let an unrelated account start an executable named nginx.exe and
// have the privileged WAF run it during a preview.
func sameAccountImage(pid uint32, me *windows.Tokenuser) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var t windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &t) != nil {
		return ""
	}
	defer t.Close()
	user, err := t.GetTokenUser()
	if err != nil || !user.User.Sid.Equals(me.User.Sid) || t.IsElevated() != windows.GetCurrentProcessToken().IsElevated() {
		return ""
	}
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

func runningNginx() (string, error) {
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(snap)
	var item windows.ProcessEntry32
	item.Size = uint32(unsafe.Sizeof(item))
	var path string
	for err = windows.Process32First(snap, &item); err == nil; err = windows.Process32Next(snap, &item) {
		if !strings.EqualFold(windows.UTF16ToString(item.ExeFile[:]), "nginx.exe") {
			continue
		}
		candidate := sameAccountImage(item.ProcessID, me)
		if candidate == "" {
			continue
		}
		if path != "" && !strings.EqualFold(path, candidate) {
			return "", errors.New("找到多个 Nginx，请用 -bin 指定需要接入的 nginx.exe。")
		}
		path = candidate
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return "", err
	}
	return path, nil
}

func platformDefaults(o *Options) error {
	if o.Adapter != "nginx" {
		return nil
	}
	if o.Binary == "" {
		o.Binary = os.Getenv("QD_NGINX_BIN")
	}
	if o.Binary == "" {
		path, err := runningNginx()
		if err != nil {
			return err
		}
		o.Binary = path
	}
	if o.Binary == "" {
		o.Binary = "nginx.exe"
	}
	bin, err := exec.LookPath(o.Binary)
	if err != nil || !filepath.IsAbs(bin) {
		return errors.New("未找到当前账户运行的 nginx.exe。若在 Docker 中，请选择容器接入。")
	}
	o.Binary = bin
	if o.Workdir == "" {
		o.Workdir = filepath.Dir(bin)
	}
	if !filepath.IsAbs(o.Workdir) {
		return errors.New("请指定 Nginx 启动目录的绝对路径。")
	}
	if o.Config == "" {
		o.Config = filepath.Join(o.Workdir, "conf", "nginx.conf")
	}
	return nil
}
