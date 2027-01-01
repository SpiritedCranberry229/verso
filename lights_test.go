package main

import "testing"

func TestDriveLights(t *testing.T) {
	a := readStats("   8       0 sda 10 0 100 0 5 0 50 0 0 0 0\n   8       1 sda1 10 0 100 0 5 0 50 0 0 0 0\nbroken line\n")
	if len(a) != 2 || a["sda1"] != [2]int64{100, 50} {
		t.Fatalf("read %v", a)
	}
	var k lights
	if k.step(a) {
		t.Error("the first reading is not activity")
	}
	b := map[string][2]int64{"sda": {100, 50}, "sda1": {100, 58}}
	if !k.step(b) {
		t.Error("a write must light up")
	}
	if l, ok := k.of("/dev/sda1"); !ok || l != [2]uint8{0, ledSteps} {
		t.Errorf("sda1 is %v %v", l, ok)
	}
	if l, _ := k.of("/dev/sda"); l != [2]uint8{} {
		t.Errorf("sda is %v", l)
	}
	for i := 0; i < ledSteps; i++ {
		k.step(b)
	}
	if l, _ := k.of("/dev/sda1"); l != [2]uint8{} || k.step(b) {
		t.Errorf("it must go out, and then be quiet: %v", l)
	}
	if _, ok := k.of("server:/share"); ok {
		t.Error("a network drive has no lights")
	}
}
