package main

import (
	"context"
	"golang.org/x/sys/windows/svc"
	"qingdun/internal/bootstrap"
	"qingdun/internal/domain"
)

type windowsService struct {
	path string
	o    domain.Options
}

func service(path string, o domain.Options) error {
	return svc.Run("QingdunWAF", windowsService{path, o})
}
func (s windowsService) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 30000}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	end := make(chan error, 1)
	go func() {
		end <- bootstrap.Run(ctx, s.path, s.o, false, func() { changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown} })
	}()
	for {
		select {
		case err := <-end:
			if err != nil {
				return false, 1
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				changes <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending, WaitHint: 30000}
				cancel()
			}
		}
	}
}
