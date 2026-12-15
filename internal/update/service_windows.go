package update

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func privileged() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("请以管理员身份运行升级脚本")
	}
	return nil
}
func privateBackup(path string) error {
	_, err := command(15*time.Second, "", filepath.Join(os.Getenv("SystemRoot"), "System32", "icacls.exe"), path, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F")
	return err
}
func serviceAction(verb string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService("QingdunWAF")
	if err != nil {
		return err
	}
	defer s.Close()
	status, err := s.Query()
	if err != nil {
		return err
	}
	want := svc.Running
	if verb == "stop" {
		want = svc.Stopped
		if status.State != want && status.State != svc.StopPending {
			_, err = s.Control(svc.Stop)
		}
	} else if status.State != want && status.State != svc.StartPending {
		err = s.Start()
	}
	if err != nil {
		return err
	}
	until := time.Now().Add(60 * time.Second)
	for time.Now().Before(until) {
		v, e := s.Query()
		if e != nil {
			return e
		}
		if v.State == want {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("轻盾服务切换超时")
}
