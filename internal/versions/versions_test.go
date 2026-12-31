package versions

import "testing"

func TestVersionsSortNumerically(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{{"0.1.76", "0.1.75", 1}, {"0.1.9", "0.1.10", -1}, {"1.2", "1.2.0", 0}, {"2.0.0", "1.99.99", 1}} {
		n, e := Compare(tc.a, tc.b)
		if e != nil || n != tc.want {
			t.Fatalf("%s vs %s = %d, %v", tc.a, tc.b, n, e)
		}
	}
	if _, err := Compare("dev", "1.0"); err == nil {
		t.Fatal("accepted invalid version")
	}
}
