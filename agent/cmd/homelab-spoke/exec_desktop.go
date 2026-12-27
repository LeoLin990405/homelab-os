package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	cp "homelab-agent/internal/controlplane"
)

const (
	maxTerminalOutputBytes = 32 * 1024
	maxScreenshotBytes     = 220 * 1024
	terminalExecTimeout    = 20 * time.Second

	errWinLockedScreenshot    = "Windows 锁屏态无法截屏，请使用 CrossDesk"
	errHeadlessLinuxScreenshot = "无图形桌面，请直接使用免密终端"
)

const macScreenshotScript = `TMP="/tmp/hl-preview-$$.jpg"
trap 'rm -f "$TMP"' EXIT
screencapture -x -t jpg "$TMP" 2>/dev/null || exit 1
sips -Z 960 -s format jpeg -s formatOptions 65 "$TMP" --out "$TMP" >/dev/null 2>&1 || true
if [ "$(wc -c < "$TMP" | tr -d ' ')" -gt 225280 ]; then
  sips -Z 720 -s format jpeg -s formatOptions 45 "$TMP" --out "$TMP" >/dev/null 2>&1 || true
fi
base64 < "$TMP" | tr -d '\r\n'
`

const winScreenshotPS = `
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$screen = [System.Windows.Forms.Screen]::PrimaryScreen
if ($null -eq $screen -or $screen.Bounds.Width -le 0) { Write-Output "LOCKED"; exit 0 }
$bounds = $screen.Bounds
$bmp = New-Object System.Drawing.Bitmap $bounds.Width, $bounds.Height
$g = [System.Drawing.Graphics]::FromImage($bmp)
try {
  $g.CopyFromScreen($bounds.Location, [System.Drawing.Point]::Empty, $bounds.Size)
} catch {
  $g.Dispose(); $bmp.Dispose()
  Write-Output "LOCKED"
  exit 0
}
$g.Dispose()
$maxW = 960
$target = $bmp
if ($bounds.Width -gt $maxW) {
  $newH = [int]([math]::Round($bounds.Height * ($maxW / [double]$bounds.Width)))
  $resized = New-Object System.Drawing.Bitmap $maxW, $newH
  $rg = [System.Drawing.Graphics]::FromImage($resized)
  $rg.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
  $rg.DrawImage($bmp, 0, 0, $maxW, $newH)
  $rg.Dispose(); $bmp.Dispose()
  $target = $resized
}
$codec = [System.Drawing.Imaging.ImageCodecInfo]::GetImageEncoders() | Where-Object { $_.MimeType -eq 'image/jpeg' } | Select-Object -First 1
$encParams = New-Object System.Drawing.Imaging.EncoderParameters 1
$encParams.Param[0] = New-Object System.Drawing.Imaging.EncoderParameter ([System.Drawing.Imaging.Encoder]::Quality), ([long]65)
$ms = New-Object System.IO.MemoryStream
$target.Save($ms, $codec, $encParams)
$target.Dispose()
[Convert]::ToBase64String($ms.ToArray())
$ms.Dispose()
`

var (
	terminalExecRunner = runTerminalCommand
	desktopAppLauncher = launchCrossDeskApp
	screenshotRunner   = runScreenshotCapture
)

type terminalExecOutcome struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

func runCmdCapture(cmd *exec.Cmd) terminalExecOutcome {
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
			if stderr.Len() == 0 {
				stderr.WriteString(err.Error())
			}
		}
	}
	return terminalExecOutcome{
		ExitCode: exitCode,
		Stdout:   capOutput(stdout.String(), maxTerminalOutputBytes),
		Stderr:   capOutput(stderr.String(), maxTerminalOutputBytes),
	}
}

func capOutput(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes] + "\n...[truncated]"
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func runTerminalCommand(ctx context.Context, target nativeHostTarget, cmdText, cwd string) (terminalExecOutcome, error) {
	tctx, cancel := context.WithTimeout(ctx, terminalExecTimeout)
	defer cancel()

	if target.Local {
		cmd := exec.CommandContext(tctx, "/bin/sh", "-s")
		if cwd != "" {
			cmd.Dir = cwd
		}
		cmd.Stdin = strings.NewReader(cmdText + "\n")
		return runCmdCapture(cmd), nil
	}

	if target.OS == "windows" {
		const preamble = "$ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=[System.Text.Encoding]::UTF8; $OutputEncoding=[System.Text.Encoding]::UTF8;\n"
		script := preamble
		if cwd != "" {
			script += "Set-Location -LiteralPath " + shellSingleQuote(cwd) + ";\n"
		}
		script += cmdText + "\n"
		encoded := encodePowerShellUTF16LE(script)
		cmd := exec.CommandContext(tctx, "ssh", "-o", "ConnectTimeout=5", "-o", "BatchMode=yes", "-o", "LogLevel=ERROR",
			target.SSHTarget, "powershell -NoProfile -NonInteractive -EncodedCommand "+encoded)
		return runCmdCapture(cmd), nil
	}

	script := cmdText + "\n"
	if cwd != "" {
		script = "cd " + shellSingleQuote(cwd) + " || exit 1\n" + script
	}
	cmd := exec.CommandContext(tctx, "ssh", "-o", "ConnectTimeout=5", "-o", "BatchMode=yes", "-o", "LogLevel=ERROR", target.SSHTarget, "sh -s")
	cmd.Stdin = strings.NewReader(script)
	return runCmdCapture(cmd), nil
}

func (c spokeConfig) execTerminalExec(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	cmdText := strings.TrimSpace(strField(args, "cmd"))
	if err := cp.ValidateTerminalCommand(cmdText); err != nil {
		return nil, err
	}
	cwd := strings.TrimSpace(strField(args, "cwd"))
	if err := cp.ValidateTerminalCwd(cwd); err != nil {
		return nil, err
	}

	start := time.Now()
	out, err := terminalExecRunner(ctx, target, cmdText, cwd)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":         out.ExitCode == 0,
		"host":       target.Host,
		"exitCode":   out.ExitCode,
		"stdout":     out.Stdout,
		"stderr":     out.Stderr,
		"durationMs": time.Since(start).Milliseconds(),
		"cwd":        cwd,
	}, nil
}

func launchCrossDeskApp(ctx context.Context, crossdeskID string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("desktop.launch requires a macOS desktop spoke")
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if crossdeskID != "" {
		pb := exec.CommandContext(tctx, "pbcopy")
		pb.Stdin = strings.NewReader(crossdeskID)
		if _, err := execStdout(pb); err != nil {
			return fmt.Errorf("copy crossdeskId to clipboard: %w", err)
		}
	}
	_, err := execStdout(exec.CommandContext(tctx, "open", "-a", "CrossDesk"))
	return err
}

func (c spokeConfig) execDesktopLaunch(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	crossdeskID := strings.TrimSpace(strField(args, "crossdeskId"))
	if err := cp.ValidateCrossDeskID(crossdeskID); err != nil {
		return nil, err
	}
	if err := desktopAppLauncher(ctx, crossdeskID); err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":       true,
		"host":     target.Host,
		"launched": true,
		"copiedId": crossdeskID,
	}, nil
}

func runScreenshotCapture(ctx context.Context, target nativeHostTarget) ([]byte, error) {
	switch target.OS {
	case "macos":
		if target.Local {
			cmd := exec.CommandContext(ctx, "/bin/sh", "-s")
			cmd.Stdin = strings.NewReader(macScreenshotScript)
			return execStdout(cmd)
		}
		return nativeSSHRunner(ctx, target.SSHTarget, "sh -s", macScreenshotScript)
	case "windows":
		return runWindowsPS(ctx, target.SSHTarget, winScreenshotPS)
	default:
		return nil, nil
	}
}

func (c spokeConfig) execDesktopScreenshot(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}

	switch target.OS {
	case "macos":
		raw, err := screenshotRunner(ctx, target)
		if err != nil || strings.TrimSpace(string(raw)) == "" {
			return map[string]any{
				"ok":     false,
				"host":   target.Host,
				"os":     "macos",
				"locked": true,
				"reason": "macOS screen capture unavailable (display locked, headless, or Screen Recording permission required); use CrossDesk",
			}, nil
		}
		return buildScreenshotPayload(target.Host, "macos", string(raw))

	case "windows":
		raw, err := screenshotRunner(ctx, target)
		if err != nil {
			return map[string]any{
				"ok":     false,
				"host":   target.Host,
				"os":     "windows",
				"locked": true,
				"reason": errWinLockedScreenshot,
			}, nil
		}
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "" || strings.EqualFold(trimmed, "LOCKED") {
			return map[string]any{
				"ok":     false,
				"host":   target.Host,
				"os":     "windows",
				"locked": true,
				"reason": errWinLockedScreenshot,
			}, nil
		}
		return buildScreenshotPayload(target.Host, "windows", trimmed)

	default:
		return map[string]any{
			"ok":       false,
			"host":     target.Host,
			"os":       target.OS,
			"headless": true,
			"reason":   errHeadlessLinuxScreenshot,
		}, nil
	}
}

func buildScreenshotPayload(host, osName, rawB64 string) (map[string]any, error) {
	clean := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, rawB64)
	if clean == "" {
		return nil, errors.New("empty screenshot data")
	}
	decoded, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return nil, fmt.Errorf("invalid screenshot base64: %w", err)
	}
	if len(decoded) > maxScreenshotBytes {
		return nil, fmt.Errorf("screenshot size %d bytes exceeds %d byte cap", len(decoded), maxScreenshotBytes)
	}
	return map[string]any{
		"ok":       true,
		"host":     host,
		"os":       osName,
		"mimeType": "image/jpeg",
		"bytes":    len(decoded),
		"dataUrl":  "data:image/jpeg;base64," + clean,
	}, nil
}
