package guardian

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestThermal(t *testing.T) {
	for _, c := range []struct {
		name                                      string
		mode, temp, start, pwm, modeWant, pwmWant int
	}{
		{"automatic", 2, 88000, -1, 0, 2, 0}, {"normal", 1, 42000, 122, 140, 1, 140},
		{"hot", 1, 76000, 140, 119, 2, 255}, {"missing", 1, -1, -1, 150, 1, 255}, {"stall", 1, 30000, 126, 0, 2, 255},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			p := filepath.Join(d, "hwmon3")
			if err := os.Mkdir(p, 0700); err != nil {
				t.Fatal(err)
			}
			for k, v := range map[string]string{"/name": "it8728", "/pwm1_enable": strconv.Itoa(c.mode), "/pwm1": strconv.Itoa(c.pwm), "/temp3_input": strconv.Itoa(c.temp), "/pwm1_auto_start": "100"} {
				if err := os.WriteFile(p+k, []byte(v), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(d+"/bios", []byte(strconv.Itoa(c.start)), 0600); err != nil {
				t.Fatal(err)
			}
			Thermal(d, d)
			if number(p+"/pwm1") != c.pwmWant || number(p+"/pwm1_enable") != c.modeWant {
				t.Fatal("thermal safety output")
			}
		})
	}
}
