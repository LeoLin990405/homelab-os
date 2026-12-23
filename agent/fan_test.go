package main

import (
	"os"
	"path/filepath"
	"testing"
)

func setupFakeHwmon(t *testing.T, rpm, pwm, pwmEnable, temp3Milli int) (string, string) {
	t.Helper()
	root := t.TempDir()
	hw := filepath.Join(root, "hwmon4")
	if err := os.MkdirAll(hw, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, val string) {
		if err := os.WriteFile(filepath.Join(hw, name), []byte(val+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("name", "it8728")
	write("fan1_input", itoa(rpm))
	write("pwm1", itoa(pwm))
	write("pwm1_enable", itoa(pwmEnable))
	write("pwm1_auto_point1_temp", "40000")
	write("pwm1_auto_point1_temp_hyst", "37000")
	write("pwm1_auto_point2_temp", "45000")
	write("pwm1_auto_point3_temp", "75000")
	write("pwm1_auto_start", "120")
	write("temp1_input", "42000")
	write("temp2_input", "47000")
	write("temp3_input", itoa(temp3Milli))
	return root, hw
}

func itoa(v int) string {
	return string([]byte(os.ExpandEnv(""))) + strconvItoa(v)
}

func strconvItoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := false
	if v < 0 {
		neg = true
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestFanControllerAutoReadAndControl(t *testing.T) {
	root, hw := setupFakeHwmon(t, 0, 255, 2, 38000)
	fc := NewFanController(t.TempDir())
	fc.hwmonRoot = root

	// Auto mode with 0 RPM should report 0% duty (not stale manual pwm=255!)
	tel := fc.Read()
	if !tel.Available || tel.Mode != "auto" || tel.RPM != 0 || tel.DutyPct != 0 {
		t.Fatalf("unexpected idle auto telemetry: %#v", tel)
	}
	if tel.AutoStartC != 40 || tel.AutoStopC != 37 || tel.AutoFullC != 75 || tel.AutoStartPct != 47 {
		t.Fatalf("unexpected auto curve points: %#v", tel)
	}

	// Switch to manual 65%
	pct := 65
	tel, err := fc.Apply(FanControlRequest{Mode: "manual", DutyPct: &pct}, true)
	if err != nil {
		t.Fatalf("manual apply failed: %v", err)
	}
	if tel.Mode != "manual" || tel.DutyPct != 65 {
		t.Fatalf("expected manual 65%%, got %#v", tel)
	}

	// Thermal guard triggers if CPU hits 76°C in low manual mode
	if err := os.WriteFile(filepath.Join(hw, "temp3_input"), []byte("76000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tel = fc.Read()
	if tel.Mode != "auto" || !tel.ThermalGuard {
		t.Fatalf("expected thermal guard revert to auto, got %#v", tel)
	}

	// Tune auto curve preset (34°C start)
	if err := os.WriteFile(filepath.Join(hw, "temp3_input"), []byte("38000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	startC := 34
	rampC := 40
	fullC := 70
	startPct := 50
	tel, err = fc.Apply(FanControlRequest{
		Mode:         "auto",
		AutoStartC:   &startC,
		AutoRampC:    &rampC,
		AutoFullC:    &fullC,
		AutoStartPct: &startPct,
	}, true)
	if err != nil {
		t.Fatalf("auto curve apply failed: %v", err)
	}
	if tel.AutoStartC != 34 || tel.AutoStopC != 31 || tel.AutoRampC != 40 || tel.AutoFullC != 70 || tel.AutoStartPct != 50 {
		t.Fatalf("unexpected tuned curve: %#v", tel)
	}
}

func TestFanFailSafe(t *testing.T) {
	root, hw := setupFakeHwmon(t, 0, 255, 2, 38000)
	fc := NewFanController(t.TempDir())
	fc.hwmonRoot = root
	pct := 85
	req := FanControlRequest{Mode: "manual", DutyPct: &pct}
	if _, err := fc.Apply(req, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(hw + "/temp3_input"); err != nil {
		t.Fatal(err)
	}
	fc.Guard()
	if readTrim(hw+"/pwm1_enable") != "2" || fc.Read().Available {
		t.Fatal("missing sensor must return to BIOS and mark unavailable")
	}
	if _, err := fc.Apply(req, true); err == nil {
		t.Fatal("manual mode without temperature")
	}
	if err := os.WriteFile(hw+"/temp3_input", []byte("38000"), 0644); err != nil {
		t.Fatal(err)
	}
	fc.RestorePersisted()
	if fc.Read().Mode != "auto" {
		t.Fatal("unsafe persisted mode")
	}
	if err := os.Remove(hw + "/pwm1"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(hw+"/pwm1", 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := fc.Apply(req, true); err == nil || readTrim(hw+"/pwm1_enable") != "2" {
		t.Fatal("partial PWM write left manual mode active")
	}
}

// Reproduce the it8728 register alias observed on the N150. A manual PWM
// write changes pwm1_auto_start too, including a possible zero.
func TestFanSharedStartRegister(t *testing.T) {
	for _, scenario := range []string{"auto", "guard", "restart", "preset"} {
		t.Run(scenario, func(t *testing.T) {
			root, hw := setupFakeHwmon(t, 0, 255, 2, 37000)
			if err := writeSysfsInt(hw+"/pwm1_auto_start", 255); err != nil {
				t.Fatal(err)
			}
			data := t.TempDir()
			fc := NewFanController(data)
			fc.hwmonRoot = root
			for _, duty := range []int{65, 0} {
				if _, err := fc.Apply(FanControlRequest{Mode: "manual", DutyPct: &duty}, true); err != nil {
					t.Fatal(err)
				}
				v, _ := readSysfsInt(hw + "/pwm1")
				if err := writeSysfsInt(hw+"/pwm1_auto_start", v); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "restart" {
				fc = NewFanController(data)
				fc.hwmonRoot = root
				fc.RestorePersisted()
			}
			want := 255
			if scenario == "guard" {
				if err := writeSysfsInt(hw+"/temp3_input", 75000); err != nil {
					t.Fatal(err)
				}
				fc.Guard()
			} else {
				req := FanControlRequest{Mode: "auto"}
				if scenario == "preset" {
					pct := 47
					req.AutoStartPct = &pct
					want = 120
				}
				if _, err := fc.Apply(req, true); err != nil {
					t.Fatal(err)
				}
			}
			if raw, ok := readSysfsInt(hw + "/pwm1_auto_start"); !ok || raw != want || readTrim(hw+"/pwm1_enable") != "2" {
				t.Fatalf("BIOS start PWM = %d, want %d", raw, want)
			}
		})
	}
}

func TestManualFloor(t *testing.T) {
	root, _ := setupFakeHwmon(t, 0, 255, 2, 37000)
	fc := NewFanController(t.TempDir())
	fc.hwmonRoot = root
	for _, n := range []int{-1, 0, 1, 29, 38, 44} {
		tel, err := fc.Apply(FanControlRequest{Mode: "manual", DutyPct: &n}, true)
		if err != nil || tel.DutyPct < 45 {
			t.Fatalf("duty %d: %v %v", n, tel, err)
		}
	}
}
