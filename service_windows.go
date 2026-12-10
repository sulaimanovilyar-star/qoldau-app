//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows/svc"
)

type qsvc struct{}

func (qsvc) Execute(args []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending}
	stop := make(chan struct{})
	go run(stop)
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for c := range req {
		switch c.Cmd {
		case svc.Interrogate:
			st <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			st <- svc.Status{State: svc.StopPending}
			close(stop)
			if db != nil {
				db.Close()
			}
			return false, 0
		}
	}
	return false, 0
}

func runAsService() bool {
	is, err := svc.IsWindowsService()
	if err != nil || !is {
		return false
	}
	isService = true
	// Обновление из «Настроек» в версиях до 1.3.5 оставляло программе закрытые права папки data:
	// ярлык «Qoldau» у директора не открывался («Access is denied»). Служба возвращает обычные права.
	if exe, err := os.Executable(); err == nil {
		inheritACL(exe)
	}
	svc.Run("QoldauApp", qsvc{})
	return true
}
