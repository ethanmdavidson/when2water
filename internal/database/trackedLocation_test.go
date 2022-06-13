package database

import (
	"strconv"
	"strings"
	"testing"
)

const (
	expectedPrecision = 2 // normalized lat/lon should have 2 decimal places
)

func FuzzNormalizeLat(f *testing.F) {
	for _, seed := range []string{"", "91", "45", "-20", "-91", "90.001", "0", "NAN"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		normal, err := NormalizeLat(in)
		if err == nil {
			actual, err := strconv.ParseFloat(normal, 64)
			if err != nil {
				t.Fatalf("Normalized value %s wasn't parseable float", normal)
			}
			if actual < -90 || actual > 90 {
				t.Fatalf("Normalized value %s (parsed to %f) out of bounds", normal, actual)
			}
			if len(normal) != strings.IndexRune(normal, '.')+expectedPrecision+1 {
				t.Fatalf("Normalized value %s has wrong precision", normal)
			}
		}
	})
}

func FuzzNormalizeLon(f *testing.F) {
	for _, seed := range []string{"", "181", "45", "-20", "-191", "180.001", "0", "NAN"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		normal, err := NormalizeLon(in)
		if err == nil {
			actual, err := strconv.ParseFloat(normal, 64)
			if err != nil {
				t.Fatalf("Normalized value %s wasn't parseable float", normal)
			}
			if actual < -180 || actual > 180 {
				t.Fatalf("Normalized value %s (parsed to %f) out of bounds", normal, actual)
			}
			if len(normal) != strings.IndexRune(normal, '.')+expectedPrecision+1 {
				t.Fatalf("Normalized value %s has wrong precision", normal)
			}
		}
	})
}
