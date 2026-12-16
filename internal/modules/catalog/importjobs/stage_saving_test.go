package importjobs

import "testing"

func TestSavingRowTotalMinorExact(t *testing.T) {
	cases := []struct {
		name  string
		qty   float64
		price int64
		want  int64
	}{
		{"whole quantity", 3, 1999, 5997},
		{"zero quantity", 0, 1999, 0},
		// 0.1*3 is 0.30000000000000004 in float; truncation used to be fine
		// here but 1.15*100 = 114.99999999999999 truncated to 114.
		{"fraction that float truncates", 1.15, 100, 115},
		{"half rounds away from zero", 0.5, 3, 2},
		{"three decimals", 2.125, 1000, 2125},
		{"large price", 12, 123456789, 1481481468},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := savingRowTotalMinor(tc.qty, tc.price); got != tc.want {
				t.Fatalf("savingRowTotalMinor(%v, %d) = %d, want %d", tc.qty, tc.price, got, tc.want)
			}
		})
	}
}
