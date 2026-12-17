//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// startCanaryProcess запускает новую версию («qoldau.exe run» в режиме пробы) в объекте задания Windows
// с «закрыть всё, когда закрыт объект»: если служба (прежняя версия) остановится, перезапустится для
// обновления или упадёт, Windows сама закроет и новую версию. stop закрывает её сразу.
func startCanaryProcess(exe string, env []string) (func(), <-chan struct{}, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("объект задания Windows: %v", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE},
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return nil, nil, fmt.Errorf("объект задания Windows: %v", err)
	}
	cmd := exec.Command(exe, "run")
	cmd.Env = env
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if err := cmd.Start(); err != nil {
		windows.CloseHandle(job)
		return nil, nil, err
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, h)
		windows.CloseHandle(h)
	}
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		windows.CloseHandle(job)
		return nil, nil, fmt.Errorf("объект задания Windows: %v", err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			windows.TerminateJobObject(job, 1)
			select {
			case <-done:
			case <-time.After(15 * time.Second):
			}
			windows.CloseHandle(job)
		})
	}
	return stop, done, nil
}
