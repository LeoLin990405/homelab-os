package hardware

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"

	"homelab-agent/internal/model"
)

func computeAutoCurve(cur *model.FanTelemetry, req FanControlRequest, biosStartPWM *int) (startC, stopC, rampC, fullC, startPct int) {
	startC = cur.AutoStartC
	if req.AutoStartC != nil {
		startC = *req.AutoStartC
	}
	if startC < 28 {
		startC = 28
	}
	if startC > 60 {
		startC = 60
	}
	rampC = cur.AutoRampC
	if req.AutoRampC != nil {
		rampC = *req.AutoRampC
	} else if rampC < startC+4 {
		rampC = startC + 5
	}
	if rampC < startC+2 {
		rampC = startC + 2
	}
	if rampC > 72 {
		rampC = 72
	}
	fullC = cur.AutoFullC
	if req.AutoFullC != nil {
		fullC = *req.AutoFullC
	}
	if fullC < rampC+10 {
		fullC = rampC + 10
	}
	if fullC > 85 {
		fullC = 85
	}
	startPct = cur.AutoStartPct
	if biosStartPWM != nil {
		startPct = int(math.Round(float64(*biosStartPWM) * 100 / 255))
	}
	if req.AutoStartPct != nil {
		startPct = *req.AutoStartPct
	}
	if startPct < 35 {
		startPct = 35
	}
	if startPct > 80 && req.AutoStartPct != nil {
		startPct = 80
	}
	stopC = startC - 3
	if stopC < 24 {
		stopC = 24
	}
	return startC, stopC, rampC, fullC, startPct
}

func (fc *FanController) applyAutoModeLocked(
	dir string,
	req FanControlRequest,
	saved *persistedFanConfig,
	armed *bool,
	undoCurve *func() error,
) error {
	// Apply custom BIOS SmartGuardian hardware curve if requested.
	if req.AutoStartC != nil || req.AutoRampC != nil || req.AutoFullC != nil || req.AutoStartPct != nil {
		cur := fc.readLocked()
		if !cur.Available {
			return errors.New("无法读取当前风扇曲线")
		}
		startC, stopC, rampC, fullC, startPct := computeAutoCurve(cur, req, fc.biosStartPWM)

		raw, ok := ReadSysfsInt(dir + "/pwm1_auto_start")
		if fc.biosStartPWM != nil {
			raw = *fc.biosStartPWM
		}
		if !ok {
			return errors.New("无法读取起步 PWM")
		}
		*undoCurve = func() error { return setCurve(dir, cur.AutoStartC, cur.AutoStopC, cur.AutoRampC, cur.AutoFullC, raw) }
		*armed = true
		if err := setCurve(dir, startC, stopC, rampC, fullC, int(math.Round(float64(startPct)*255/100))); err != nil {
			return err
		}
		saved.AutoStartC = startC
		saved.AutoRampC = rampC
		saved.AutoFullC = fullC
		saved.AutoStartPct = startPct
	}
	if err := fc.enableAutoLocked(dir, *undoCurve == nil); err != nil {
		return fmt.Errorf("切换自动温控模式失败: %w", err)
	}
	fc.thermalGuard = false
	return nil
}

func (fc *FanController) applyManualModeLocked(dir string, req FanControlRequest, saved *persistedFanConfig, armed *bool) error {
	pct := 60
	if req.DutyPct != nil {
		pct = *req.DutyPct
	}
	if pct > 100 {
		pct = 100
	}
	// Avoid stall/whine zone (1..44%) on small 4-pin PWM router fans.
	if pct < 45 {
		pct = 45
	}
	// Reject low manual duty if CPU is already hot.
	if t3, ok := ReadSysfsInt(filepath.Join(dir, "temp3_input")); pct < 100 && (!ok || t3 <= 0 || t3 >= fanThermalGuardTempC*1000) {
		return errors.New("CPU 温度不可用或已达 75°C，拒绝降低转速")
	}
	pwmVal := int(math.Round(float64(pct) * 255.0 / 100.0))
	if err := fc.rememberStartLocked(dir); err != nil {
		return err
	}
	saved.BIOSStartPWM = fc.biosStartPWM
	*armed = true
	if err := WriteSysfsInt(filepath.Join(dir, "pwm1_enable"), 1); err != nil {
		return fmt.Errorf("切换手动模式失败: %w", err)
	}
	if err := WriteSysfsInt(filepath.Join(dir, "pwm1"), pwmVal); err != nil {
		return fmt.Errorf("写入 PWM 占空比失败: %w", err)
	}
	fc.thermalGuard = false
	saved.DutyPct = pct
	return nil
}

func (fc *FanController) applyFullModeLocked(dir string, saved *persistedFanConfig, armed *bool) error {
	if err := fc.rememberStartLocked(dir); err != nil {
		return err
	}
	saved.BIOSStartPWM = fc.biosStartPWM
	*armed = true
	if err := WriteSysfsInt(filepath.Join(dir, "pwm1_enable"), 1); err != nil {
		return fmt.Errorf("切换满速模式失败: %w", err)
	}
	if err := WriteSysfsInt(filepath.Join(dir, "pwm1"), 255); err != nil {
		return fmt.Errorf("写入满速 PWM 失败: %w", err)
	}
	fc.thermalGuard = false
	saved.DutyPct = 100
	return nil
}

func verifyAppliedFanTelemetry(tel *model.FanTelemetry, mode string, saved persistedFanConfig) bool {
	expected := mode
	if mode == "manual" && saved.DutyPct == 100 {
		expected = "full"
	}
	if !tel.Available || tel.Mode != expected || (mode == "manual" && tel.DutyPct != saved.DutyPct) {
		return false
	}
	if saved.AutoStartC > 0 {
		if tel.AutoStartC != saved.AutoStartC ||
			tel.AutoStopC != saved.AutoStartC-3 ||
			tel.AutoRampC != saved.AutoRampC ||
			tel.AutoFullC != saved.AutoFullC ||
			tel.AutoStartPct != saved.AutoStartPct {
			return false
		}
	}
	return true
}

func setCurve(dir string, start, stop, ramp, full, pwm int) error {
	points := []struct {
		name string
		val  int
	}{
		{"pwm1_auto_point1_temp", start * 1000},
		{"pwm1_auto_point2_temp", ramp * 1000},
		{"pwm1_auto_point3_temp", full * 1000},
	}
	// Raise high limits before the lower ones. Lower in reverse order.
	for i := len(points) - 1; i >= 0; i-- {
		p := points[i]
		if old, ok := ReadSysfsInt(dir + "/" + p.name); ok && p.val > old {
			if err := WriteSysfsInt(dir+"/"+p.name, p.val); err != nil {
				return err
			}
		}
	}
	for _, p := range points {
		if err := WriteSysfsInt(dir+"/"+p.name, p.val); err != nil {
			return err
		}
	}
	if err := WriteSysfsInt(dir+"/pwm1_auto_point1_temp_hyst", stop*1000); err != nil {
		return err
	}
	return WriteSysfsInt(dir+"/pwm1_auto_start", pwm)
}
