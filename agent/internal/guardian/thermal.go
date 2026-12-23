package guardian

import (
	"homelab-agent/internal/sysx"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func FanLock(dir string) (func(), error) {
	f, err := os.OpenFile(dir+"/fan.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}
func number(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return -1
	}
	return n
}
func CachePWM(value int) error {
	return sysx.Replace(Runtime+"/bios", []byte(strconv.Itoa(value)), 0600, false)
}
func Thermal(root, dir string) {
	entries, _ := filepath.Glob(root + "/hwmon*")
	for _, path := range entries {
		name, _ := os.ReadFile(path + "/name")
		if !strings.HasPrefix(string(name), "it87") || number(path+"/pwm1_enable") != 1 {
			continue
		}
		release, err := FanLock(dir)
		if err == nil {
			defer release()
		} else if fresh("publisher", "ok", 50*1e9) {
			continue
		}
		if number(path+"/pwm1_enable") != 1 {
			continue
		}
		temp, pwm := number(path+"/temp3_input"), number(path+"/pwm1")
		if pwm >= 253 || (temp > 0 && temp < 75000 && pwm >= 114) {
			continue
		}
		// Maximum duty first. On this IT87 the auto-start and manual register alias.
		write := func(k string, v int) bool { return os.WriteFile(path+"/"+k, []byte(strconv.Itoa(v)+"\n"), 0644) == nil }
		if !write("pwm1", 255) {
			log.Print("watchdog: full PWM unavailable")
			continue
		}
		start := number(dir + "/bios")
		if start >= 89 && start <= 255 && write("pwm1_auto_start", start) && number(path+"/pwm1_auto_start") == start && write("pwm1_enable", 2) && number(path+"/pwm1_enable") == 2 {
			log.Print("watchdog: restored automatic cooling")
		} else {
			write("pwm1", 255)
			log.Print("watchdog: emergency full cooling")
		}
		_ = sysx.Replace(dir+"/thermal", []byte("auto"), 0600, false)
	}
}
