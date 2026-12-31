package main

import "testing"

func TestCheckToolchain(t *testing.T) {
	mod := []byte("module example\n\ngo 1.26.0\n\ntoolchain go1.26.12\n")
	for _, tc := range []struct {
		name, running string
		mod           []byte
		ok            bool
	}{
		{"同じ", "go1.26.12", mod, true},
		{"配布元の印つき", "go1.26.12-X:nodwarf5", mod, true},
		{"違うバージョン", "go1.27.5-X:nodwarf5", mod, false},
		{"前方だけ同じ", "go1.26.1", mod, false},
		{"toolchain の行がない", "go1.27.5", []byte("module example\n\ngo 1.26.0\n"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := CheckToolchain(tc.mod, tc.running); (err == nil) != tc.ok {
				t.Errorf("CheckToolchain(%q) = %v, ok = %v", tc.running, err, tc.ok)
			}
		})
	}
}
