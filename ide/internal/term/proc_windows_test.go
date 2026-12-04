package term

import "syscall"

func childArgv() []string {
	return []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`$p = Start-Process ping.exe -ArgumentList '-n','30','127.0.0.1' -WindowStyle Hidden -PassThru; Write-Output ('CHILD=' + $p.Id + '='); Start-Sleep 30`}
}

func alive(pid int) bool {
	const synchronize = 0x00100000
	h, err := syscall.OpenProcess(synchronize, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	ev, err := syscall.WaitForSingleObject(h, 0)
	return err == nil && ev == syscall.WAIT_TIMEOUT
}
