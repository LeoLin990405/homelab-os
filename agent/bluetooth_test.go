package main

import (
	"errors"
	"os"
	"testing"
	"time"
)

func btFixture(t *testing.T) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/bluetooth-fictional.txt")
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestBluetoothToolClassRefusesOtherCommands(t *testing.T) {
	_, err := runToolCmd(t.Context(), toolCmd{Class: "ap-log", Name: "fictional-unregistered-command", Timeout: time.Second, MaxOut: 1024})
	if !errors.Is(err, errToolUnavailable) {
		t.Fatal("unregistered AP command passed the guard")
	}
}
