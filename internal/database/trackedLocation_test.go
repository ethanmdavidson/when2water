package database

import (
	"strconv"
	"strings"
	"testing"
)

func TestNormalizeLat(t *testing.T) {
	for _, testVal := range []string{"91", "90.001", "12345.12345"} {
		normal, err := NormalizeLat(testVal)
		if err != nil {
			t.Error(err)
		}
		if normal != "90.00" {
			t.Errorf("Normal lat should be 90.00, got %s", normal)
		}
	}
	for _, testVal := range []string{"-90.00", "15.01", "55.55"} {
		normal, err := NormalizeLat(testVal)
		if err != nil {
			t.Error(err)
		}
		if normal != testVal {
			t.Errorf("Normal lat should be %s, got %s", testVal, normal)
		}
	}
}

func FuzzNormalizeLat(f *testing.F) {
	for _, seed := range []string{"", "91", "45", "-20", "-91", "90.001", "0", "NAN", "12345.12345"} {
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

func TestNormalizeLon(t *testing.T) {
	for _, testVal := range []string{"181", "180.001", "12345.12345"} {
		normal, err := NormalizeLon(testVal)
		if err != nil {
			t.Error(err)
		}
		if normal != "180.00" {
			t.Errorf("Normal lon should be 180.00, got %s", normal)
		}
	}
	for _, testVal := range []string{"-180.00", "15.01", "99.99"} {
		normal, err := NormalizeLon(testVal)
		if err != nil {
			t.Error(err)
		}
		if normal != testVal {
			t.Errorf("Normal lon should be %s, got %s", testVal, normal)
		}
	}
}

func FuzzNormalizeLon(f *testing.F) {
	for _, seed := range []string{"", "181", "45", "-20", "-191", "180.001", "0", "NAN", "12345.12345"} {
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
