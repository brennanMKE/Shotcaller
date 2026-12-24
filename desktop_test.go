package main

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"
)

func TestTray(t *testing.T) {
	alpha := func(s PageState, x, y int) uint32 {
		img, err := png.Decode(bytes.NewReader(trayIcon(s, color.Black)))
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, a := img.At(x, y).RGBA()
		return a >> 8
	}
	if alpha(PageState{}, 22, 22) != 0 || alpha(PageState{MicOn: true}, 22, 22) != 255 {
		t.Error("the middle must show the microphone")
	}
	if alpha(PageState{}, 33, 10) != 255 || alpha(PageState{Working: true}, 33, 10) != 0 {
		t.Error("the ring must show work")
	}
	if alpha(PageState{}, 36, 8) != 0 || alpha(PageState{Needs: true}, 36, 8) != 255 {
		t.Error("a dot must show that something waits for the person")
	}
	if got := trayStatus(PageState{Phase: "working", Needs: true}); got != "Needs you, microphone off" {
		t.Error(got)
	}
	if got := trayStatus(PageState{Phase: "working", MicOn: true}); got != "Working, microphone on" {
		t.Error(got)
	}
	if got := trayStatus(PageState{Phase: "idle"}); got != "Ready, microphone off" {
		t.Error(got)
	}
}
